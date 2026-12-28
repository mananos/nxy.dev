// The search of the web of nxy shell: pi-web-access, loaded from here so that
// Pi starts even without it. nxy gives its file in NXY_WEB_ENTRY.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export default async function (pi: ExtensionAPI) {
	// Its notice of a new version is only said, and written in the folder of Pi,
	// with a screen: while the session starts it is told there is none.
	const quiet = (ctx: any) =>
		new Proxy(ctx, { get: (target, key) => (key === "hasUI" ? false : Reflect.get(target, key)) });
	const own = new Proxy(pi, {
		get: (target: any, key) => {
			if (key === "on") {
				return (name: string, handler: (event: unknown, ctx: any) => unknown) =>
					target.on(name, name === "session_start" ? (event: unknown, ctx: any) => handler(event, quiet(ctx)) : handler);
			}
			const value = target[key];
			return typeof value === "function" ? value.bind(target) : value;
		},
	});
	try {
		const loaded: any = await import(process.env.NXY_WEB_ENTRY ?? "");
		await loaded.default(own);
	} catch (error) {
		const why = String((error as Error)?.message ?? error).split("\n")[0].slice(0, 300);
		// The key is reserved: nxy takes it as the web search that did not load.
		pi.on("session_start", (_event, ctx) => ctx.ui.setStatus("nxy:web", why));
	}
}
