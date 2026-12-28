package pi

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

type fakeSearchers struct {
	yes   bool
	fails error
}

func (f *fakeSearchers) Allowed() bool { return f.yes }

func (f *fakeSearchers) Allow() error {
	if f.fails != nil {
		return f.fails
	}
	f.yes = true
	return nil
}

// search asks for a tool as the extension does with one that searches the web.
func (c *client) search(found, tool, input string) {
	c.t.Helper()
	c.send("buscador " + found + " " + tool + " " + input)
}

// asked waits for the question of a search and returns it.
func (c *client) asked(found, tool, input string) chat.Ask {
	c.t.Helper()
	c.search(found, tool, input)
	c.until(ofType(chat.Question))
	return *c.question(c.lastQuestion()).Question
}

// unasked searches and expects no question at all.
func (c *client) unasked(found, tool, input string) {
	c.t.Helper()
	before := c.count(chat.Question)
	c.search(found, tool, input)
	c.turn()
	if c.count(chat.Question) != before {
		c.t.Errorf("%s asked: %+v", found, c.events)
	}
}

func (c *client) reply(a chat.Answer) {
	c.t.Helper()
	c.answer(c.lastQuestion(), a)
	c.turn()
}

// One yes, the first time, is for the web: it says where the search goes, and
// after it nothing is asked about searchers. Which one answers is of the
// extension, and the step says it.
func TestWebOneYes(t *testing.T) {
	yes, no := true, false
	const (
		exa   = `{"providers":["exa"]}`
		brave = `{"providers":["brave"],"key":true}`
		two   = `{"providers":["exa","brave"],"key":true}`
		query = `{"query":"go context"}`
	)

	t.Run("the first search asks, also without asking, and then no more", func(t *testing.T) {
		for _, noAsk := range []bool{false, true} {
			known := &fakeSearchers{}
			c := open(t, Options{Searchers: known, Mode: unasked(noAsk)})
			got := c.asked(exa, "web_search", query)
			want := chat.Ask{Kind: chat.AskPermission, Tool: "llamada-1", Title: "web_search", Message: "go context", Covers: chat.CoversCall,
				Search: &chat.Search{Query: "go context", Searcher: "Exa", Site: "exa.ai", Reuses: true}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("question = %+v %+v", got, got.Search)
			}
			c.reply(chat.Answer{Confirmed: &yes})
			// only that time: it asks again; a no keeps nothing
			c.asked(exa, "web_search", query)
			c.reply(chat.Answer{Confirmed: &no, Always: true})
			if known.yes {
				t.Error("a no was kept")
			}
			c.asked(exa, "web_search", query)
			c.reply(chat.Answer{Confirmed: &yes, Always: true})
			// another searcher, several, one that cannot be told and the other tool
			c.unasked(brave, "web_search", query)
			c.unasked(two, "web_search", query)
			c.unasked(`{}`, "web_search", query)
			c.unasked(exa, "source_check", `{"claim":"algo"}`)
			// nothing fixes the searcher
			want2 := []string{allowed, refused, allowed, allowed, allowed, allowed, allowed}
			if got := c.verdicts(); !reflect.DeepEqual(got, want2) {
				t.Errorf("verdicts = %q", got)
			}
		}
	})

	t.Run("one that cannot be told has no yes for good", func(t *testing.T) {
		known := &fakeSearchers{}
		c := open(t, Options{Searchers: known, Mode: chat.ModeYolo})
		for _, found := range []string{`{}`, `{"providers":["all"]}`, `{"providers":["exa","no es un nombre"]}`} {
			got := c.asked(strings.ReplaceAll(found, " ", "\u00a0"), "web_search", query)
			if got.Covers != chat.CoversOnce || got.Search == nil || got.Search.Searcher != "" {
				t.Errorf("%s: %+v %+v", found, got, got.Search)
			}
			c.reply(chat.Answer{Confirmed: &yes, Always: true})
		}
		if known.yes {
			t.Error("kept a yes without knowing where")
		}
	})

	t.Run("the step says who answered, and why none did", func(t *testing.T) {
		of := func(tool string, details map[string]any, text string) *chat.Web {
			d, _ := json.Marshal(details)
			c, _ := json.Marshal(text)
			return (&result{Content: c, Details: d}).web(tool, false)
		}
		failed := map[string]any{"queryCount": 1, "successfulQueries": 0, "queryProviders": []any{map[string]any{"providers": []string{}}}}
		for text, want := range map[string]chat.WebReason{
			"**Provider:** unknown\n\nError: Auto provider search failed:\n  - Exa: Exa MCP error: HTTP 429\n  - Brave: Brave API error 500":          chat.WebLimit,
			"**Provider:** unknown\n\nError: Configured search routing exhausted:\n  - searxng [quota]: SearXNG said no\n  - duckduckgo: unavailable": chat.WebLimit,
			"**Provider:** unknown\n\nError: Auto provider search failed:\n  - Exa: fetch failed":                                                     chat.WebOffline,
		} {
			if got := of("web_search", failed, text); got == nil || got.Reason != want {
				t.Errorf("%q: %+v", text, got)
			}
		}
		// what a page or a later part says is not why it failed
		if got := of("web_search", failed, "Error: se rompió\n\nalgo\n  - 429"); got != nil {
			t.Errorf("read past the error: %+v", got)
		}
		got := of("web_search", map[string]any{"queryCount": 1, "successfulQueries": 1,
			"queryProviders": []any{map[string]any{"providers": []string{"brave"}}}}, "**Provider:** brave")
		if got == nil || got.Searcher != "Brave" || got.Reason != "" {
			t.Errorf("answered by another: %+v", got)
		}
	})

	t.Run("a yes that cannot be kept runs and warns", func(t *testing.T) {
		c := open(t, Options{Searchers: &fakeSearchers{fails: errors.New("disco lleno")}})
		c.asked(exa, "web_search", query)
		c.reply(chat.Answer{Confirmed: &yes, Always: true})
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed}) {
			t.Errorf("verdicts = %q", got)
		}
		if !slices.ContainsFunc(c.told(), func(s string) bool { return strings.Contains(s, "disco lleno") }) {
			t.Errorf("told %q", c.told())
		}
	})

	t.Run("the file with the keys of the search is not read", func(t *testing.T) {
		for _, noAsk := range []bool{false, true} {
			c := open(t, Options{Mode: unasked(noAsk)})
			c.free("read", `{"path":"web-search.json"}`)
			if got := c.verdicts(); len(got) != 1 || !strings.HasPrefix(got[0], `{"allow":false`) {
				t.Errorf("verdicts = %q", got)
			}
		}
	})
}

// testWebSearcher runs nxy.ts with node, with a configuration of the search of
// the person.
func testWebSearcher(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "nxy.ts"), string(extensionSource))
	mustFile(t, filepath.Join(dir, "package.json"), `{"type":"module"}`)
	sdk := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
	mustFile(t, filepath.Join(sdk, "package.json"), `{"type":"module","main":"index.js"}`)
	mustFile(t, filepath.Join(sdk, "index.js"), "export const getAgentDir = () => \"\";\n")
	mustFile(t, filepath.Join(dir, "drive.mjs"), `import { writeFileSync, rmSync } from "node:fs";
import { join } from "node:path";
const extension = (await import("./nxy.ts")).default;
const handlers = {};
const path = "/x/node_modules/pi-web-access/dist/index.js";
const pi = {
	on: (name, handler) => { (handlers[name] ??= []).push(handler); },
	registerTool: () => {},
	registerCommand: () => {},
	getAllTools: () => ["web_search", "source_check", "buscar", "bash"].map((name) => ({ name, sourceInfo: { source: "npm", path } })),
};
extension(pi);
const file = join(process.env.PI_CODING_AGENT_DIR, "web-search.json");
const out = [];
for (const one of JSON.parse(process.argv[2])) {
	if (one.config === undefined) rmSync(file, { force: true });
	else writeFileSync(file, typeof one.config === "string" ? one.config : JSON.stringify(one.config));
	process.env.NXY_WEB_SEARCHER = one.fixed ?? "";
	const event = { toolCallId: "c", toolName: one.tool ?? "web_search", input: { ...one.input } };
	let request;
	const ctx = {
		cwd: ".",
		model: one.model,
		modelRegistry: { isUsingOAuth: () => false },
		ui: { input: async (_title, text) => { request = text; return JSON.stringify({ allow: true }); } },
	};
	await handlers.tool_call[0](event, ctx);
	out.push({ search: JSON.parse(request).search ?? null, request, input: event.input });
}
console.log(JSON.stringify(out));
`)
	type searched struct {
		Providers    []string
		Key, Account bool
		Fixed        bool
		Others       []string // never told
	}
	asks := map[string]any{"provider": "tavily", "model": "uno", "workflow": "summary-review"}
	cases := []struct {
		name string
		one  map[string]any
		want *searched
	}{
		{"without anything it is Exa", map[string]any{}, &searched{Providers: []string{"exa"}}},
		{"the configured one", map[string]any{"config": map[string]any{"provider": "Brave", "braveApiKey": "clave-secreta"}}, &searched{Providers: []string{"brave"}, Key: true, Fixed: true}},
		{"several configured", map[string]any{"config": map[string]any{"provider": []string{"tavily", "exa"}}}, &searched{Providers: []string{"tavily", "exa"}}},
		{"the first of the routing", map[string]any{"config": map[string]any{"searchRouting": map[string]any{"providers": []string{"brave", "exa"}}}}, &searched{Providers: []string{"brave"}}},
		{"SearXNG configured", map[string]any{"config": map[string]any{"searxngBaseUrl": "http://x"}}, &searched{Providers: []string{"searxng"}}},
		{"a model of Codex", map[string]any{"model": map[string]any{"provider": "openai-codex"}}, &searched{Providers: []string{"openai"}, Account: true}},
		{"all configured cannot be told", map[string]any{"config": map[string]any{"provider": "all"}}, &searched{}},
		{"nor a broken config", map[string]any{"config": "{"}, &searched{}},
		{"a renamed tool", map[string]any{"tool": "buscar", "config": map[string]any{"toolNames": map[string]any{"webSearch": "buscar"}}}, &searched{Providers: []string{"exa"}}},
		{"another tool", map[string]any{"tool": "bash"}, nil},
		{"a key for another is not proposed", map[string]any{"config": map[string]any{"braveApiKey": "clave-secreta"}}, &searched{Providers: []string{"exa"}}},
		{"what the model asks for does not count", map[string]any{"input": asks, "config": map[string]any{"provider": "brave"}}, &searched{Providers: []string{"brave"}, Fixed: true}},
		{"nor on source_check", map[string]any{"tool": "source_check", "input": asks}, &searched{Providers: []string{"exa"}}},
		{"one of a routing of one is fixed", map[string]any{"config": map[string]any{"searchRouting": map[string]any{"providers": []string{"brave"}}}}, &searched{Providers: []string{"brave"}, Fixed: true}},
		{"a list of one with a routing is not", map[string]any{"config": map[string]any{"provider": []string{"brave"}, "searchRouting": map[string]any{"providers": []string{"exa"}}}}, &searched{Providers: []string{"brave"}}},
		{"the one of nxy rules over the config", map[string]any{"fixed": "tavily", "input": asks, "config": map[string]any{"provider": "brave", "tavilyApiKey": "clave-secreta"}}, &searched{Providers: []string{"tavily"}, Key: true, Fixed: true}},
		{"and with a broken config", map[string]any{"fixed": "brave", "tool": "source_check", "config": "{"}, &searched{Providers: []string{"brave"}, Fixed: true}},
	}
	var ones []map[string]any
	for _, c := range cases {
		ones = append(ones, c.one)
	}
	arg, _ := json.Marshal(ones)
	cmd := exec.Command(node, "drive.mjs", string(arg))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PI_CODING_AGENT_DIR="+t.TempDir(), "NXY_WORDS={}", "NXY_WEB=", "NXY_PROVIDERS=", "NXY_TOOLS=",
		"SEARXNG_BASE_URL=", "EXA_API_KEY=", "BRAVE_API_KEY=", "TAVILY_API_KEY=", "OPENAI_API_KEY=", "KAGI_API_KEY=",
		"PERPLEXITY_API_KEY=", "LINKUP_API_KEY=", "YDC_API_KEY=", "FIRECRAWL_API_KEY=", "JINA_API_KEY=", "PARALLEL_API_KEY=",
		"TINYFISH_API_KEY=", "VALYU_API_KEY=")
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		if strings.Contains(errs.String(), "ERR_UNKNOWN_FILE_EXTENSION") {
			t.Skip("this node does not run TypeScript")
		}
		t.Fatalf("%v: %s", err, errs.String())
	}
	var got []struct {
		Search  *searched
		Request string
		Input   map[string]any
	}
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(cases) {
		t.Fatalf("%v: %s", err, out)
	}
	for i, c := range cases {
		s := got[i].Search
		if s != nil && len(s.Providers) == 0 {
			s.Providers = nil
		}
		if !reflect.DeepEqual(s, c.want) {
			t.Errorf("%s: %+v", c.name, got[i].Search)
		}
		if strings.Contains(got[i].Request, "clave-secreta") {
			t.Errorf("%s: a key in %s", c.name, got[i].Request)
		}
		// the searcher, its model and the page of review are not of the model
		if web := c.want != nil; web {
			chosen, _ := c.one["fixed"].(string)
			if chosen != "" && got[i].Input["provider"] != chosen {
				t.Errorf("%s: it goes to %v", c.name, got[i].Input["provider"])
			}
			for _, key := range []string{"provider", "model", "workflow"} {
				if v, has := got[i].Input[key]; has && (key != "provider" || chosen == "") {
					t.Errorf("%s: %s stays %v", c.name, key, v)
				}
			}
		}
	}
}
