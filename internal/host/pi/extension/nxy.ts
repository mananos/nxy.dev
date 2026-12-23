// The extension nxy loads into Pi: before any tool that is not reading or
// searching it asks the person, and it blocks the tool unless the answer is yes.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const free = new Set(["read", "grep", "find", "ls"]);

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
		if (free.has(event.toolName)) return undefined;
		// The title is reserved: nxy takes it as a request of permission.
		const request = JSON.stringify({ id: event.toolCallId, tool: event.toolName, input: event.input });
		const answer = await ctx.ui.input("nxy:permiso", request, { signal: ctx.signal });
		let verdict: { allow?: boolean; reason?: string } | undefined;
		try {
			verdict = JSON.parse(answer ?? "");
		} catch {
			verdict = undefined; // cancelled: it is a no
		}
		if (verdict?.allow === true) return undefined;
		const why = verdict?.reason ? `: ${verdict.reason}` : "";
		return { block: true, reason: `La persona no dio permiso para usar esta herramienta${why}` };
	});
}
