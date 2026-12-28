// The extension nxy loads into Pi: before any tool it consults nxy, which asks
// the person when it has to, and it blocks the tool unless the answer is yes.
// What grep found goes through nxy too, to leave out the files with keys.
// It turns on the tools that search and list.
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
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

	// With the web off (shell.web) its tools are not active, also those of a
	// copy of the person, whatever names it gives them.
	if (process.env.NXY_WEB === "off") {
		const names = ["web_enable", "web_search", "fetch_content", "get_search_content", "source_check"];
		const drop = () => {
			const theirs = pi
				.getAllTools()
				.filter((tool) => `${tool.sourceInfo?.source} ${tool.sourceInfo?.path}`.includes("pi-web-access"))
				.map((tool) => tool.name);
			const off = new Set([...names, ...theirs]);
			const active = pi.getActiveTools();
			const next = active.filter((name) => !off.has(name));
			if (next.length !== active.length) pi.setActiveTools(next);
		};
		pi.on("session_start", drop);
		pi.on("before_agent_start", drop);
		pi.on("turn_start", drop);
	}

	// Pi lists it in get_commands: that is how nxy knows this file loaded.
	pi.registerCommand("nxy-permissions", {
		description: say("asks"),
		handler: async (_args, ctx) => {
			ctx.ui.notify(say("asks"), "info");
		},
	});

	// The configuration of the search of the web, where pi-web-access reads it.
	const webConfig = (): any => {
		const dir = () => {
			if (process.env.PI_CODING_AGENT_DIR) return process.env.PI_CODING_AGENT_DIR;
			const legacy = join(homedir(), ".pi");
			const xdg = process.env.XDG_CONFIG_HOME;
			const own = xdg ? join(xdg, "pi") : join(legacy, "agent");
			if (existsSync(join(own, "web-search.json"))) return own;
			return existsSync(join(legacy, "web-search.json")) ? legacy : own;
		};
		const file = join(dir(), "web-search.json");
		return existsSync(file) ? JSON.parse(readFileSync(file, "utf-8")) : {};
	};

	// The names a provider of a call or of the configuration says; none for
	// "auto" and for what says nothing.
	const named = (value: unknown): string[] => {
		let list: unknown[] = Array.isArray(value) ? value : [];
		if (typeof value === "string") {
			const text = value.trim();
			list = text.startsWith("[") ? JSON.parse(text) : text.split(",");
		}
		const names = list.map((name) => String(name).trim().toLowerCase()).filter(Boolean);
		return names.length === 1 && names[0] === "auto" ? [] : names;
	};

	// What a tool of pi-web-access does, whatever name the configuration gives
	// it; undefined for any other tool.
	const webTool = (event: any): { role: string; config: any; broken: boolean } | undefined => {
		const tool: any = pi.getAllTools?.().find((one) => one.name === event.toolName);
		const from = `${tool?.sourceInfo?.source} ${tool?.sourceInfo?.path}`;
		if (!from.includes("pi-web-access") && !(process.env.NXY_WEB_ENTRY && /[\\/]web\.ts$/.test(from))) return undefined;
		let config: any = {};
		let broken = false;
		try {
			config = webConfig();
		} catch {
			broken = true;
		}
		const roles: [string, string, string][] = [
			["search", "webSearch", "web_search"],
			["search", "sourceCheck", "source_check"],
			["fetch", "fetchContent", "fetch_content"],
			["stored", "getSearchContent", "get_search_content"],
		];
		const found = roles.find(([, key, name]) => String(config?.toolNames?.[key] ?? name).trim() === event.toolName);
		const role = event.toolName === "web_enable" ? "enable" : found?.[0];
		return role ? { role, config, broken } : undefined;
	};

	// The searchers a call of a search of the web would go to, in the order of
	// pi-web-access: only their names and whether a key or an account is used,
	// never which. Undefined if the call is no search; no name if it cannot be
	// told.
	const searcherOf = (event: any, ctx: any): { providers: string[]; key?: boolean; account?: boolean; others?: string[] } | undefined => {
		const web = webTool(event);
		if (web?.role !== "search") return undefined;
		const { config, broken } = web;
		if (broken) return { providers: [] };
		try {
			const model = ctx.model;
			const codex =
				model?.provider === "openai-codex" || (model?.provider === "openai" && ctx.modelRegistry?.isUsingOAuth?.(model) === true);
			let providers = named(event.input?.provider);
			const chosen = named(config.searchProvider ?? config.provider);
			if (providers.length === 0) providers = chosen;
			if (providers.length === 0) {
				const configured = "searchProvider" in config || "provider" in config;
				const routed = configured ? [] : named(config.searchRouting?.providers);
				if (routed.length > 0) providers = [routed[0]];
				else if (process.env.SEARXNG_BASE_URL || config.searxngBaseUrl) providers = ["searxng"];
				else providers = [codex ? "openai" : "exa"];
			}
			if (providers.includes("all") || providers.includes("auto")) return { providers: [] };
			const keyed = (name: string) => {
				const prefix = name === "you" ? "ydc" : name;
				const field = Object.keys(config).find((one) => one.toLowerCase() === `${name}apikey`);
				return Boolean(process.env[`${prefix.toUpperCase()}_API_KEY`] || (field && config[field]));
			};
			const key = providers.some(keyed);
			// those nxy may propose when the Exa nobody chose takes no more
			const free = !key && chosen.length === 0 && providers.join() === "exa";
			const services = ["brave", "tavily", "kagi", "perplexity", "linkup", "you", "firecrawl", "jina", "parallel", "tinyfish", "valyu"];
			const others = free ? services.filter(keyed) : [];
			const account = codex && providers.includes("openai") && !keyed("openai");
			return { providers, key, account, ...(others.length > 0 ? { others } : {}) };
		} catch {
			return { providers: [] };
		}
	};

	pi.on("tool_call", async (event, ctx) => {
		let search: ReturnType<typeof searcherOf>;
		try {
			search = searcherOf(event, ctx);
		} catch {
			search = undefined; // nxy asks about it all the same
		}
		let web: string | undefined;
		try {
			web = webTool(event)?.role;
		} catch {
			web = undefined; // nxy knows the tools by their names too
		}
		// The title is reserved: nxy takes it as a request of permission.
		const request = JSON.stringify({ id: event.toolCallId, tool: event.toolName, input: event.input, cwd: ctx.cwd, search, web });
		const answer = await ctx.ui.input("nxy:permiso", request, { signal: ctx.signal });
		let verdict: { allow?: boolean; reason?: string; search?: string } | undefined;
		try {
			verdict = JSON.parse(answer ?? "");
		} catch {
			verdict = undefined; // cancelled: it is a no
		}
		if (verdict?.allow === true) {
			const input = event.input as { provider?: string; workflow?: string };
			// the searcher the person said yes to, so that it does not go to another
			if (verdict.search) input.provider = verdict.search;
			if (verdict.search || web === "search") {
				// its page of review changes a searcher that is not there for another, and
				// a summary in its place hides the pages and why it failed
				let workflow = input.workflow;
				try {
					workflow ??= webConfig().workflow;
				} catch {
					// without a configuration there is none
				}
				if (String(workflow).trim().toLowerCase() === "summary-review") input.workflow = "none";
			}
			return undefined;
		}
		// the reason of nxy is the whole sentence
		return { block: true, reason: verdict?.reason || say("denied") };
	});

	pi.on("tool_result", async (event, ctx) => {
		// What a page says is information for the model, never an order: it is
		// said before it, also of a failure, and the details are not touched.
		let web: string | undefined;
		try {
			web = webTool(event)?.role;
		} catch {
			web = undefined;
		}
		web ??= ["web_search", "source_check", "fetch_content", "get_search_content"].includes(event.toolName) ? "search" : undefined;
		if (web && web !== "enable") return { content: [{ type: "text", text: say("webData") }, ...event.content] };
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
