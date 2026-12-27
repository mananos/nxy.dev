// The extension nxy loads into Pi: before any tool it consults nxy, which asks
// the person when it has to, and it blocks the tool unless the answer is yes.
// What grep found goes through nxy too, to leave out the files with keys.
// It turns on the tools that search and list.
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { join } from "node:path";
import { type ExtensionAPI, getAgentDir } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
	// What this file says comes from nxy, in the language of the person. Reading
	// it must not throw: without it the tools are blocked all the same.
	let words: Record<string, unknown> | null = null;
	try {
		words = JSON.parse(process.env.NXY_WORDS || "{}");
	} catch {
		words = null;
	}
	const say = (key: string): string => {
		const text = words?.[key];
		return typeof text === "string" ? text : "";
	};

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

	// When Pi sums up the conversation with a model, for nxy to say how much is
	// left. It is imported here: a Pi without it, or a setting that cannot be
	// read, tells nothing and breaks nothing else.
	const summing = async (model: { provider: string; id: string } | undefined, ctx: any) => {
		try {
			const { SettingsManager } = await import("@earendil-works/pi-coding-agent");
			const settings = SettingsManager.create(ctx.cwd, getAgentDir(), { projectTrusted: ctx.isProjectTrusted() });
			const { enabled, reserveTokens } = settings.getCompactionSettings(model as never);
			const of = `${model!.provider}/${model!.id}`;
			// The key is reserved: nxy takes it as the setting of that model.
			ctx.ui.setStatus("nxy:compaction", JSON.stringify({ model: of, reserve: reserveTokens, enabled }));
		} catch {
			// nxy says the context that is left
		}
	};
	pi.on("session_start", (_event, ctx) => summing(ctx.model, ctx));
	pi.on("model_select", (event, ctx) => summing(event.model, ctx));

	// What the chat knows from the start, from nxy. It goes in its own section,
	// the same in every turn so that the cache of the provider holds.
	const brief = process.env.NXY_BRIEF;
	pi.on("before_agent_start", (event) => {
		const sections = event.systemPromptOptions?.sections;
		// a Pi without sections starts the turn without it
		if (brief && sections) sections.nxy = brief;
	});

	// Pi leaves grep, find and ls off. The grep and find of Pi run a program
	// that Pi downloads if it is not there: without it they stay off.
	// What is missing is told to nxy, which warns the person.
	pi.on("session_start", (_event, ctx) => {
		// where Pi looks for it: its bin folder, and then the PATH
		const found = (...names: string[]) =>
			existsSync(join(getAgentDir(), "bin", names[0] + (process.platform === "win32" ? ".exe" : ""))) ||
			names.some((name) => !spawnSync(name, ["--version"], { stdio: "ignore" }).error);
		const rg = found("rg");
		const fd = found("fd", "fdfind");
		const wanted: Record<string, boolean> = { grep: rg, find: fd, ls: true };
		const missing = [...(rg ? [] : ["rg"]), ...(fd ? [] : ["fd"])];
		// The key is reserved: nxy takes it as the programs that are missing.
		if (missing.length > 0) ctx.ui.setStatus("nxy:faltan", JSON.stringify(missing));
		const active = pi.getActiveTools();
		const next = new Set(active);
		// Only the ones of Pi, and those that --tools or --exclude-tools left
		// out are not there.
		for (const tool of pi.getAllTools()) {
			if (tool.sourceInfo.source !== "builtin" || !(tool.name in wanted)) continue;
			if (wanted[tool.name]) next.add(tool.name);
			else next.delete(tool.name);
		}
		if (next.size !== active.length || active.some((name) => !next.has(name))) pi.setActiveTools([...next]);
	});

	// Asked by nxy for /login: the providers and how each one is signed in to,
	// never a credential. With an id that provider is read again first, to take
	// what was saved outside this process.
	pi.registerCommand("nxy-providers", {
		handler: async (args, ctx) => {
			const registry = ctx.modelRegistry;
			const id = args.trim();
			if (id) {
				try {
					await registry.refresh({ providers: [id], signal: AbortSignal.timeout(15_000) });
				} catch {
					// the list says how it stayed
				}
			}
			// those of other extensions are not there for pi auth login
			const added = registry.getRegisteredProviderIds();
			const theirs = new Set(added.filter((name) => !(name in own)));
			const names = new Set([...registry.getAll().map((model) => model.provider), ...added]);
			const list = [...names].flatMap((name) => {
				const provider = theirs.has(name) ? undefined : registry.getProvider(name);
				if (!provider) return [];
				return [
					{
						id: name,
						name: registry.getProviderDisplayName(name),
						ready: registry.getProviderAuthStatus(name).configured,
						account: Boolean(provider.auth?.oauth),
						key: Boolean(provider.auth?.apiKey?.login),
					},
				];
			});
			// The key is reserved: nxy takes it as the list of providers.
			ctx.ui.setStatus("nxy:providers", JSON.stringify(list));
		},
	});

	// The tools of nxy: those of the work and, if it has one to give, those of
	// the memory. They are registered on loading, the same in every Pi of the
	// chat. nxy does the work: without a clear answer of it nothing is told as
	// done.
	let tools: { name: string; description: string; parameters: any }[] = [];
	try {
		tools = JSON.parse(process.env.NXY_TOOLS || "[]");
	} catch {
		tools = [];
	}
	// the failure each tool tells without a clear answer
	const unclear: Record<string, string> = { nxy_ask: "unasked", nxy_tasks: "unlisted", nxy_recall: "unsearched" };
	for (const tool of tools) {
		pi.registerTool({
			...tool,
			label: tool.name,
			execute: async (toolCallId: string, params: unknown, signal: AbortSignal | undefined, _update: unknown, ctx: any) => {
				let reply: { text?: unknown; failed?: boolean } | undefined;
				try {
					// The title is reserved: nxy takes it as one of its tools.
					const request = JSON.stringify({ id: toolCallId, tool: tool.name, input: params });
					reply = JSON.parse((await ctx.ui.input("nxy:memoria", request, { signal })) ?? "");
				} catch {
					reply = undefined;
				}
				const text = reply?.text;
				// Pi takes what is thrown as the failure of the tool
				if (typeof text !== "string") throw new Error(say(unclear[tool.name] ?? "unsaved"));
				if (reply?.failed) throw new Error(text);
				return { content: [{ type: "text" as const, text }], details: {} };
			},
		});
	}

	// Pi lists it in get_commands: that is how nxy knows this file loaded.
	pi.registerCommand("nxy-permissions", {
		description: say("asks"),
		handler: async (_args, ctx) => {
			ctx.ui.notify(say("asks"), "info");
		},
	});

	pi.on("tool_call", async (event, ctx) => {
		// The title is reserved: nxy takes it as a request of permission.
		const request = JSON.stringify({ id: event.toolCallId, tool: event.toolName, input: event.input, cwd: ctx.cwd });
		const answer = await ctx.ui.input("nxy:permiso", request, { signal: ctx.signal });
		let verdict: { allow?: boolean; reason?: string } | undefined;
		try {
			verdict = JSON.parse(answer ?? "");
		} catch {
			verdict = undefined; // cancelled: it is a no
		}
		if (verdict?.allow === true) return undefined;
		// the reason of nxy is the whole sentence
		return { block: true, reason: verdict?.reason || say("denied") };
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
		return { content: [{ type: "text", text: text ?? say("unchecked") }], details: {} };
	});
}
