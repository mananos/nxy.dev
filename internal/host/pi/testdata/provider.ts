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
	const wait = context.messages.filter((m: any) => m.role !== "system").at(-1);
	setTimeout(() => {
		const last = context.messages.filter((m: any) => m.role !== "system").at(-1);
		events.push({ type: "start", partial: output });
		output.usage.input = Math.ceil(JSON.stringify(context.messages).length / 4);
		output.usage.output = 10;
		output.usage.totalTokens = output.usage.input + output.usage.output;
		let reply = "";
		if (last.role !== "toolResult") {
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
