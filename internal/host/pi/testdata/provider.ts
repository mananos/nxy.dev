// Only for the tests: a provider without an account that calls no model. A
// message "<tool> <json>" asks for that tool, and the result of a tool, or the
// reason it was blocked, is said back, and any other message is echoed; "carpeta"
// says the folder of Claude that
// is set, "herramientas" the names of the tools declared to the model, and
// "memoria" what nxy adds to the prompt and to the tools. A
// request to sum up the conversation gets a summary, or, asked to take care of
// "frenado", no answer until it is aborted. It says it spent a token each four
// letters of what it was given. It is registered also under the name of the
// bridge. The model "ojos" takes images: to a message with them it says the type
// and the width of each one, in order; "despacio" takes it a while to answer.
//
// A message "guion [[tool, input], ...]" asks for those tools one by one and
// ends with "listo."; "$id" in an input is the name the last trimmed output gave,
// and a step that needs it is skipped if there is none. With NXY_TEST_SIZES,
// what each request sends is noted in that file.
//
// A review of an action is told by what it would do:with "rechazado" in its
// input it says to ask, with "basura" it answers something else, with "colgado"
// it does not answer until it is aborted, and anything else is a yes. It costs
// 0.25. It fails what the bridge would not send apart. Each review, why one was
// refused and each abort are noted in the file of NXY_TEST_REVIEWS.
import { appendFileSync } from "node:fs";
import { createAssistantMessageEventStream } from "@earendil-works/pi-ai";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const textOf = (content: any): string =>
	typeof content === "string" ? content : content.map((part: any) => part.text ?? "").join("");

// The width of a PNG or a GIF, from its header.
function widthOf(image: any): number {
	const data = Buffer.from(image.data, "base64");
	return image.mimeType === "image/gif" ? data.readUInt16LE(6) : data.readUInt32BE(16);
}

// The system messages say which tools are added and removed, in order.
function declared(messages: any[]): string {
	const names = new Set<string>();
	for (const message of messages) {
		if (message.role !== "system") continue;
		for (const tool of message.toolsRemoved ?? []) names.delete(tool.name);
		for (const tool of message.toolsAdded ?? []) names.add(tool.name);
	}
	return [...names].sort().join(",");
}

// What nxy adds to what the model is given: its section of the prompt, as the
// system messages leave it, and the declarations of its tools.
function ofNxy(messages: any[]): string {
	let section: string | null = null;
	const tools = new Map<string, unknown>();
	for (const message of messages) {
		if (message.role !== "system") continue;
		if (message.sections && "nxy" in message.sections) section = message.sections.nxy;
		for (const tool of message.toolsRemoved ?? []) tools.delete(tool.name);
		for (const tool of message.toolsAdded ?? []) {
			if (tool.name.startsWith("nxy_")) tools.set(tool.name, [tool.description, tool.parameters]);
		}
	}
	return JSON.stringify({ section, tools: [...tools].sort() });
}

// What a request sends: the text the chat starts with, the declarations of the
// tools, and the text of the messages, with the calls and their results.
function sizes(messages: any[]) {
	const system: string[] = [];
	const tools = new Map<string, unknown>();
	let said = 0;
	for (const message of messages) {
		if (message.role === "system") {
			system.push(textOf(message.content ?? []), ...Object.values(message.sections ?? {}).map((s) => String(s ?? "")));
			for (const tool of message.toolsRemoved ?? []) tools.delete(tool.name);
			for (const tool of message.toolsAdded ?? []) tools.set(tool.name, [tool.name, tool.description, tool.parameters]);
			continue;
		}
		if (typeof message.content === "string") said += message.content.length;
		else {
			for (const part of message.content) {
				if (part.type === "text") said += part.text.length;
				if (part.type === "toolCall") said += part.name.length + JSON.stringify(part.arguments).length;
			}
		}
	}
	const start = system.join("");
	const declarations = JSON.stringify([...tools].sort().map(([, tool]) => tool));
	return { system: start.length, tools: declarations.length, messages: said, start: start + declarations };
}

// The next step of a script, or nothing when it is done.
function scripted(messages: any[]): { name: string; arguments: any; done: number } | string | undefined {
	const rest = messages.filter((m: any) => m.role !== "system");
	const from = rest.findLastIndex((m: any) => m.role === "user");
	const asked = from < 0 ? "" : textOf(rest[from].content);
	if (!asked.startsWith("guion ")) return undefined;
	const results = rest.slice(from).filter((m: any) => m.role === "toolResult");
	const step = JSON.parse(asked.slice("guion ".length))[results.length];
	if (!step) return "listo.";
	let input = JSON.stringify(step[1]);
	if (input.includes("$id")) {
		const id = /nxy_output[^"]*"([0-9a-f]+)"/.exec(textOf(results.at(-1)?.content ?? []))?.[1];
		if (!id) return "listo.";
		input = input.replaceAll("$id", id);
	}
	return { name: step[0], arguments: JSON.parse(input), done: rest.filter((m: any) => m.role === "toolResult").length };
}

// The instructions of nxy for a review start like this.
const isReview = (messages: any[]): boolean =>
	messages[0]?.role === "system" && textOf(messages[0].content).startsWith("You review one action");

function note(line: string) {
	if (process.env.NXY_TEST_REVIEWS) appendFileSync(process.env.NXY_TEST_REVIEWS, line + "\n");
}

// Why the bridge of Claude would not send a request out of the conversation.
function notApart(messages: any[], options?: any): string {
	const rest = messages.filter((m: any) => m.role !== "system");
	if (declared(messages)) return "tools";
	if (rest.length !== 1 || rest[0].role !== "user") return "messages";
	const content = rest[0].content;
	if (typeof content !== "string" && !content.every((part: any) => part.type === "text")) return "content";
	if (options?.cacheRetention !== "none") return "cacheRetention";
	return "";
}

function review(events: any, output: any, messages: any[], options?: any) {
	const end = (stopReason: "stop" | "error" | "aborted", text: string) => {
		output.stopReason = stopReason;
		output.usage.input = 100;
		output.usage.output = 10;
		output.usage.totalTokens = 110;
		output.usage.cost.total = 0.25;
		if (stopReason === "stop") {
			output.content.push({ type: "text", text });
			events.push({ type: "text_start", contentIndex: 0, partial: output });
			events.push({ type: "text_delta", contentIndex: 0, delta: text, partial: output });
			events.push({ type: "text_end", contentIndex: 0, content: text, partial: output });
			events.push({ type: "done", reason: stopReason, message: output });
		} else {
			output.errorMessage = text;
			events.push({ type: "error", reason: stopReason, error: output });
		}
		events.end();
	};
	setTimeout(() => {
		events.push({ type: "start", partial: output });
		const why = notApart(messages, options);
		if (why) {
			note(`refused: ${why}`);
			return end("error", why);
		}
		const asked = textOf(messages.at(-1).content);
		note(asked);
		const input = JSON.stringify(JSON.parse(asked).action.input);
		if (input.includes("colgado")) {
			const abort = () => {
				note("abortado");
				end("aborted", "aborted");
			};
			if (options?.signal?.aborted) abort();
			else options?.signal?.addEventListener("abort", abort, { once: true });
		} else if (input.includes("basura")) end("stop", "claro, dale");
		else if (input.includes("rechazado")) end("stop", JSON.stringify({ decision: "ask", reason: "nadie lo pidió" }));
		else end("stop", JSON.stringify({ decision: "allow", reason: "la persona lo pidió" }));
	}, 0);
}

function stream(model: any, context: any, options?: any) {
	const events = createAssistantMessageEventStream();
	const output: any = {
		role: "assistant",
		content: [],
		api: model.api,
		provider: model.provider,
		model: model.id,
		usage: {
			input: 0,
			output: 0,
			cacheRead: 0,
			cacheWrite: 0,
			totalTokens: 0,
			cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
		},
		stopReason: "pending",
		timestamp: Date.now(),
	};
	if (isReview(context.messages)) {
		review(events, output, context.messages, options);
		return events;
	}
	const wait =context.messages.filter((m: any) => m.role !== "system").at(-1);
	setTimeout(() => {
		const last = context.messages.filter((m: any) => m.role !== "system").at(-1);
		events.push({ type: "start", partial: output });
		output.usage.input = Math.ceil(JSON.stringify(context.messages).length / 4);
		output.usage.output = 10;
		output.usage.totalTokens = output.usage.input + output.usage.output;
		let reply = "";
		if (process.env.NXY_TEST_SIZES) appendFileSync(process.env.NXY_TEST_SIZES, JSON.stringify(sizes(context.messages)) + "\n");
		const next = scripted(context.messages);
		if (typeof next === "object") {
			const call = { type: "toolCall" as const, id: `guion-${next.done + 1}`, name: next.name, arguments: next.arguments };
			output.content.push(call);
			events.push({ type: "toolcall_start", contentIndex: 0, partial: output });
			events.push({ type: "toolcall_end", contentIndex: 0, toolCall: call as any, partial: output });
			output.stopReason = "toolUse";
			events.push({ type: "done", reason: output.stopReason, message: output });
			return events.end();
		}
		if (next) reply = next;
		else if (last.role !== "toolResult") {
			const asked = textOf(last.content);
			// Pi sends the whole of it, or the start of a turn that it cuts in two
			if (asked.startsWith("<conversation>") || asked.startsWith("# Conversation")) {
				reply = "RESUMEN de la charla";
				if (asked.includes("Additional focus: frenado")) {
					const abort = () => {
						output.stopReason = "aborted";
						events.push({ type: "error", reason: "aborted", error: output });
						events.end();
					};
					if (options?.signal?.aborted) abort();
					else options?.signal?.addEventListener("abort", abort, { once: true });
					return;
				}
			}
			if (asked === "carpeta") reply = `carpeta: ${process.env.CLAUDE_CONFIG_DIR ?? ""}.`;
			if (asked === "herramientas") reply = `herramientas: ${declared(context.messages)}.`;
			if (asked === "memoria") reply = ofNxy(context.messages);
			if (asked === "despacio") reply = "listo.";
			const images = typeof last.content === "string" ? [] : last.content.filter((part: any) => part.type === "image");
			if (images.length) reply = `imágenes: ${images.map((i: any) => `${i.mimeType} ${widthOf(i)}`).join(", ")}.`;
			// any other message, as those that waited in the queue while a tool ran
			if (!reply && !/^\S+ \{/.test(asked)) reply = `eco: ${asked}.`;
		}
		if (last.role === "toolResult" || reply) {
			const text = reply || "resultado: " + textOf(last.content);
			output.content.push({ type: "text", text });
			events.push({ type: "text_start", contentIndex: 0, partial: output });
			events.push({ type: "text_delta", contentIndex: 0, delta: text, partial: output });
			events.push({ type: "text_end", contentIndex: 0, content: text, partial: output });
			output.stopReason = "stop";
		} else {
			const said = textOf(last.content);
			const space = said.indexOf(" ");
			const call = {
				type: "toolCall",
				id: "llamada-1",
				name: said.slice(0, space),
				arguments: JSON.parse(said.slice(space + 1)),
			};
			output.content.push(call);
			events.push({ type: "toolcall_start", contentIndex: 0, partial: output });
			events.push({ type: "toolcall_end", contentIndex: 0, toolCall: call as any, partial: output });
			output.stopReason = "toolUse";
		}
		events.push({ type: "done", reason: output.stopReason, message: output });
		events.end();
	}, textOf(wait.content) === "despacio" ? 2000 : 0);
	return events;
}

export default function (pi: ExtensionAPI) {
	for (const name of ["prueba", "claude-bridge"]) pi.registerProvider(name, {
		baseUrl: "http://127.0.0.1:9",
		apiKey: "sin-cuenta",
		api: "prueba-api",
		streamSimple: stream,
		models: [
			{
				id: "ojos",
				name: "Ojos",
				reasoning: false,
				input: ["text", "image"],
				cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
				contextWindow: 100000,
				maxTokens: 1000,
			},
			{
				id: "prueba",
				name: "Prueba",
				reasoning: false,
				input: ["text"],
				cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
				contextWindow: 100000,
				maxTokens: 1000,
			},
		],
	});
}
