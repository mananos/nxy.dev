// The extension nxy loads into Pi: before any tool that is not reading or
// searching it asks the person, and it blocks the tool unless the answer is yes.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const free = new Set(["read", "grep", "find", "ls"]);

export default function (pi: ExtensionAPI) {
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
