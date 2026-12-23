// The extension nxy loads into Pi: before any tool it consults nxy, which asks
// the person when it has to, and it blocks the tool unless the answer is yes.
// What grep found goes through nxy too, to leave out the files with keys.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
	// The environment of each provider comes from nxy, by its name. It is set
	// only while that provider is the chosen one, and undone on leaving it.
	const own: Record<string, Record<string, string>> = JSON.parse(process.env.NXY_PROVIDERS || "{}");
	const before = new Map<string, string | undefined>();
	const choose = (provider: string | undefined) => {
		for (const [name, value] of before) {
			if (value === undefined) delete process.env[name];
			else process.env[name] = value;
		}
		before.clear();
		for (const [name, value] of Object.entries(own[provider ?? ""] ?? {})) {
			before.set(name, process.env[name]);
			process.env[name] = value;
		}
	};
	pi.on("session_start", (_event, ctx) => choose(ctx.model?.provider));
	pi.on("model_select", (event) => choose(event.model.provider));

	// Pi lists it in get_commands: that is how nxy knows this file loaded.
	pi.registerCommand("nxy-permisos", {
		description: "nxy pide permiso antes de cada herramienta que no sea leer o buscar",
		handler: async (_args, ctx) => {
			ctx.ui.notify("nxy pide permiso antes de cada herramienta que no sea leer o buscar", "info");
		},
	});

	pi.on("tool_call", async (event, ctx) => {
		// The title is reserved: nxy takes it as a request of permission.
		const request = JSON.stringify({ id: event.toolCallId, tool: event.toolName, input: event.input, cwd: ctx.cwd });
		const answer = await ctx.ui.input("nxy:permiso", request, { signal: ctx.signal });
		let verdict: { allow?: boolean; reason?: string; blocked?: boolean } | undefined;
		try {
			verdict = JSON.parse(answer ?? "");
		} catch {
			verdict = undefined; // cancelled: it is a no
		}
		if (verdict?.allow === true) return undefined;
		if (verdict?.blocked && verdict.reason) return { block: true, reason: verdict.reason };
		const why = verdict?.reason ? `: ${verdict.reason}` : "";
		return { block: true, reason: `La persona no dio permiso para usar esta herramienta${why}` };
	});

	pi.on("tool_result", async (event, ctx) => {
		if (event.toolName !== "grep" || event.isError) return undefined;
		// It must not throw: Pi would then hand the model what was found.
		let text: string | undefined;
		try {
			const output = event.content.map((part) => (part.type === "text" ? part.text : "")).join("");
			const request = JSON.stringify({ id: event.toolCallId, input: event.input, cwd: ctx.cwd, output });
			const answer = await ctx.ui.input("nxy:grep", request, { signal: ctx.signal });
			const checked = JSON.parse(answer ?? "");
			if (typeof checked?.text === "string") text = checked.text;
		} catch {
			text = undefined; // no clear answer: nothing is shown
		}
		// the details may hold what was found too
		return { content: [{ type: "text", text: text ?? "nxy no pudo revisar lo encontrado: no se muestra nada." }], details: {} };
	});
}
