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

	// For what was spent: whether the model is used with the account of a plan
	// and, if Pi has no price of it, that of the same model in another provider.
	// One that runs here or is free has none. No credential is read.
	const here = /^(localhost|127\..*|0\.0\.0\.0|\[::1\]|10\..*|192\.168\..*|172\.(1[6-9]|2\d|3[01])\..*|.*\.local|[^.:\[]+)$/;
	const local = (url: unknown) => {
		try {
			return here.test(new URL(String(url)).hostname);
		} catch {
			return false;
		}
	};
	const pricing = (model: any, ctx: any) => {
		try {
			if (!model) return;
			const has = (cost: any) => cost?.input > 0 && cost?.output > 0;
			const told: Record<string, unknown> = { model: `${model.provider}/${model.id}` };
			if (ctx.modelRegistry?.isUsingOAuth?.(model) === true) told.plan = true;
			if (local(model.baseUrl) || model.id.endsWith(":free")) told.free = true;
			else if (!has(model.cost)) {
				const name = (id: string) => id.slice(id.lastIndexOf("/") + 1);
				const same = (ctx.modelRegistry?.getAll() ?? []).filter((one: any) => name(one.id) === name(model.id) && has(one.cost));
				// that of who makes it, if the id says who
				const cost = (same.find((one: any) => model.id.startsWith(`${one.provider}/`)) ?? same[0])?.cost;
				if (cost) told.price = { input: cost.input, output: cost.output, cacheRead: cost.cacheRead, cacheWrite: cost.cacheWrite };
			}
			// The key is reserved: nxy takes it as the price of the model.
			ctx.ui.setStatus("nxy:precio", JSON.stringify(told));
		} catch {
			// nxy shows no estimate
		}
	};
	pi.on("session_start", (_event, ctx) => pricing(ctx.model, ctx));
	pi.on("model_select", (event, ctx) => pricing(event.model, ctx));

	// The limits of the plan come in the headers of the responses. nxy names
	// those of each provider: only they are sent, and only when they change.
	let limitHeaders: Record<string, string[]> = {};
	try {
		limitHeaders = JSON.parse(process.env.NXY_LIMITS || "{}");
	} catch {
		limitHeaders = {};
	}
	let limitsSent = "";
	pi.on("after_provider_response", (event, ctx) => {
		try {
			const provider = ctx.model?.provider;
			const names = limitHeaders[provider ?? ""];
			if (!Array.isArray(names)) return;
			const found = names.filter((name) => typeof event.headers?.[name] === "string");
			if (found.length === 0) return;
			const told = JSON.stringify({ provider, headers: Object.fromEntries(found.map((name) => [name, event.headers[name]])) });
			if (told === limitsSent) return;
			// The key is reserved: nxy takes it as the limits of the plan.
			ctx.ui.setStatus("nxy:limites", told);
			limitsSent = told;
		} catch {
			// the chat goes on without them
		}
	});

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
	const unclear: Record<string, string> = { nxy_ask: "unasked", nxy_tasks: "unlisted", nxy_recall: "unsearched", nxy_output: "unread", nxy_locate: "unlocated" };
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

	// The searcher the person chose in nxy, the only one a search goes to; empty on
	// automatic.
	const chosenSearcher = () => String(process.env.NXY_WEB_SEARCHER ?? "");

	// The searchers a call of a search of the web would go to first, in the order
	// of pi-web-access, without what the model asked for: only their names and
	// whether a key or an account is used, never which, and whether it is fixed,
	// by nxy or by the configuration of the person, so that no other is tried.
	// Undefined if the call is no search; no name if it cannot be told.
	const searcherOf = (event: any, ctx: any): { providers: string[]; key?: boolean; account?: boolean; fixed?: boolean } | undefined => {
		const web = webTool(event);
		if (web?.role !== "search") return undefined;
		const { config, broken } = web;
		const chosen = chosenSearcher();
		if (broken && !chosen) return { providers: [] };
		try {
			const model = ctx.model;
			const codex =
				model?.provider === "openai-codex" || (model?.provider === "openai" && ctx.modelRegistry?.isUsingOAuth?.(model) === true);
			const own = config.searchProvider ?? config.provider;
			let providers = chosen ? [chosen] : named(own);
			// a list goes on by the routing; one by its name does not
			let fixed = Boolean(chosen) || (providers.length === 1 && (typeof own === "string" || !config.searchRouting));
			if (providers.length === 0) {
				const configured = "searchProvider" in config || "provider" in config;
				const routed = configured ? [] : named(config.searchRouting?.providers);
				fixed = routed.length === 1;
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
			const account = codex && providers.includes("openai") && !keyed("openai");
			return { providers, key, account, fixed };
		} catch {
			return { providers: [] };
		}
	};

	// A review of an action: a request apart to the model of the chat, with no
	// tools and out of the conversation. nxy writes it and judges what it says:
	// here it is only sent. What cannot be told is a failure, never a yes.
	const review = async (order: { id: string; system: string; message: string; wait?: number }, ctx: any) => {
		const id = order.id;
		const cut = new AbortController();
		const stop = () => cut.abort();
		let timer: ReturnType<typeof setTimeout> | undefined;
		// what it spent is told apart once nobody waits for it
		const spent = (message: unknown) => {
			try {
				// The key is reserved: nxy takes it as the spend of a review.
				ctx.ui.setStatus("nxy:gasto", JSON.stringify({ id, message }));
			} catch {
				// the chat is gone
			}
		};
		try {
			if (!ctx.model || ctx.signal?.aborted) return { id, failed: true };
			ctx.signal?.addEventListener("abort", stop, { once: true });
			const given = new Promise<null>((resolve) => cut.signal.addEventListener("abort", () => resolve(null), { once: true }));
			const context = {
				systemPrompt: order.system,
				messages: [{ role: "user" as const, content: [{ type: "text" as const, text: order.message }], timestamp: Date.now() }],
			};
			const result = ctx.modelRegistry
				.streamSimple(ctx.model, context, { signal: cut.signal, cacheRetention: "none", maxRetries: 0 })
				.result();
			timer = setTimeout(stop, order.wait ?? 20_000);
			const message = await Promise.race([result, given]);
			if (message && !cut.signal.aborted) return { id, message };
			result.then(spent, () => {});
			return { id, late: true };
		} catch {
			return { id, failed: true };
		} finally {
			clearTimeout(timer);
			ctx.signal?.removeEventListener("abort", stop);
		}
	};

	const decided = async (event: any, ctx: any) => {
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
		let about: string | undefined;
		try {
			about = pi.getAllTools?.().find((tool) => tool.name === event.toolName)?.description;
		} catch {
			about = undefined;
		}
		const consult = async (title: string, body: string) => {
			const answer = await ctx.ui.input(title, body, { signal: ctx.signal });
			try {
				return JSON.parse(answer ?? "");
			} catch {
				return undefined; // cancelled: it is a no
			}
		};
		// The titles are reserved: nxy takes them as a request of permission and
		// as what a review said.
		const request = JSON.stringify({ id: event.toolCallId, tool: event.toolName, input: event.input, cwd: ctx.cwd, search, web, about });
		let verdict = await consult("nxy:permiso", request);
		// nxy may send it to be reviewed, and again if things changed meanwhile
		while (verdict?.allow !== true && verdict?.review) {
			verdict = await consult("nxy:revision", JSON.stringify(await review(verdict.review, ctx)));
		}
		if (verdict?.allow === true) {
			if (web === "search" || event.toolName === "web_search" || event.toolName === "source_check") {
				// Which searcher answers, the change to another and the page of review
				// are of the configuration of the person, never of the model. A model
				// of a searcher cannot be asked without naming the searcher.
				const input = event.input as { provider?: string; model?: string; workflow?: string };
				delete input.provider;
				// a fixed one is asked by its name: then no other is tried
				if (chosenSearcher()) input.provider = chosenSearcher();
				delete input.model;
				delete input.workflow;
				// Without a terminal nobody can answer the page of review: it is
				// not opened, also if the person turned it on. A summary without
				// a page stays.
				if (process.env.NXY_WEB_REVIEW === "off") {
					let configured = "";
					try {
						configured = String(webConfig().workflow ?? "").trim().toLowerCase();
					} catch {
						configured = ""; // a broken configuration: no page
					}
					if (configured !== "auto-summary") input.workflow = "none";
				}
			}
			return undefined;
		}
		// the reason of nxy is the whole sentence
		return { block: true, reason: verdict?.reason || say("denied") };
	};

	pi.on("tool_call", async (event, ctx) => {
		try {
			return await decided(event, ctx);
		} catch {
			return { block: true, reason: say("denied") }; // never run on a failure
		}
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
		// The output of a command goes to nxy, which may leave of it what matters.
		// Without a clear answer it stays as it is. A call another tool made is for
		// that tool to read whole.
		if (event.toolName === "bash") {
			if ((event as { parentToolCallId?: string }).parentToolCallId) return undefined;
			try {
				const output = event.content.map((part) => (part.type === "text" ? part.text : "")).join("");
				const file = (event.details as { fullOutputPath?: string } | undefined)?.fullOutputPath;
				const request = JSON.stringify({ id: event.toolCallId, input: event.input, output, failed: event.isError, file });
				// The title is reserved: nxy takes it as the output of a command.
				const reply = JSON.parse((await ctx.ui.input("nxy:recorte", request, { signal: ctx.signal })) ?? "");
				if (typeof reply?.text !== "string") return undefined;
				return { content: [{ type: "text", text: reply.text }] };
			} catch {
				return undefined;
			}
		}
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
