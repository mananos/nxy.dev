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
	"strconv"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

type fakeSearchers struct {
	yes   []string
	fails error
}

func (f *fakeSearchers) Allowed(name string) bool { return slices.Contains(f.yes, name) }

func (f *fakeSearchers) Allow(names ...string) error {
	if f.fails != nil {
		return f.fails
	}
	f.yes = append(f.yes, names...)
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

func TestWebConsent(t *testing.T) {
	yes, no := true, false
	const (
		exa   = `{"providers":["exa"]}`
		brave = `{"providers":["brave"],"key":true}`
		two   = `{"providers":["exa","brave"],"key":true}`
		query = `{"query":"go context"}`
		onExa = `{"allow":true,"search":"exa"}`
	)

	t.Run("the first search of each searcher asks, also without asking", func(t *testing.T) {
		for _, noAsk := range []bool{false, true} {
			known := &fakeSearchers{}
			c := open(t, Options{Searchers: known, NoAsk: noAsk})
			got := c.asked(exa, "web_search", query)
			want := chat.Ask{Kind: chat.AskPermission, Tool: "llamada-1", Title: "web_search", Message: "go context", Covers: chat.CoversCall,
				Search: &chat.Search{Query: "go context", Searcher: "Exa", Site: "exa.ai", Reuses: true}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("question = %+v %+v", got, got.Search)
			}
			c.reply(chat.Answer{Confirmed: &yes})
			// only that time: it asks again, and a yes for good is kept
			c.asked(exa, "web_search", query)
			if len(known.yes) != 0 {
				t.Errorf("kept %q", known.yes)
			}
			c.reply(chat.Answer{Confirmed: &yes, Always: true})
			c.unasked(exa, "web_search", `{"query":"otra"}`)
			c.unasked(exa, "source_check", `{"claim":"algo"}`)
			// another one asks again, and a no keeps nothing
			other := c.asked(brave, "web_search", query)
			if s := other.Search; s == nil || s.Searcher != "Brave" || !s.Key || s.Reuses {
				t.Errorf("other = %+v", s)
			}
			c.reply(chat.Answer{Confirmed: &no, Always: true})
			if !slices.Equal(known.yes, []string{"exa"}) {
				t.Errorf("kept %q", known.yes)
			}
			want2 := []string{onExa, onExa, onExa, onExa, refused}
			if got := c.verdicts(); !reflect.DeepEqual(got, want2) {
				t.Errorf("verdicts = %q", got)
			}
		}
	})

	t.Run("several at once are all named and kept", func(t *testing.T) {
		known := &fakeSearchers{yes: []string{"exa"}}
		c := open(t, Options{Searchers: known})
		got := c.asked(two, "web_search", `{"queries":["a","b"]}`)
		if s := got.Search; s == nil || s.Searcher != "Exa, Brave" || s.Site != "exa.ai, brave.com" || s.Query != "a\nb" {
			t.Errorf("question = %+v", s)
		}
		c.reply(chat.Answer{Confirmed: &yes, Always: true})
		c.unasked(two, "web_search", query)
		if got := c.verdicts(); got[len(got)-1] != `{"allow":true,"search":"exa,brave"}` {
			t.Errorf("verdicts = %q", got)
		}
	})

	t.Run("one that cannot be told is asked about every time and not fixed", func(t *testing.T) {
		known := &fakeSearchers{yes: []string{"exa"}}
		c := open(t, Options{Searchers: known, NoAsk: true})
		for _, found := range []string{`{}`, `{"providers":["all"]}`, `{"providers":["exa","no es un nombre"]}`} {
			got := c.asked(strings.ReplaceAll(found, " ", "\u00a0"), "web_search", query)
			if got.Covers != chat.CoversOnce || got.Search == nil || got.Search.Searcher != "" {
				t.Errorf("%s: %+v %+v", found, got, got.Search)
			}
			c.reply(chat.Answer{Confirmed: &yes, Always: true})
		}
		// nor without what the extension tells of the searcher
		c.ask("web_search", query)
		c.until(ofType(chat.Question))
		c.reply(chat.Answer{Confirmed: &yes, Always: true})
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed, allowed, allowed, allowed}) {
			t.Errorf("verdicts = %q", got)
		}
		if !slices.Equal(known.yes, []string{"exa"}) {
			t.Errorf("kept %q", known.yes)
		}
	})

	t.Run("a yes that cannot be kept runs and warns", func(t *testing.T) {
		c := open(t, Options{Searchers: &fakeSearchers{fails: errors.New("disco lleno")}})
		c.asked(exa, "web_search", query)
		c.reply(chat.Answer{Confirmed: &yes, Always: true})
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{onExa}) {
			t.Errorf("verdicts = %q", got)
		}
		if !slices.ContainsFunc(c.told(), func(s string) bool { return strings.Contains(s, "disco lleno") }) {
			t.Errorf("told %q", c.told())
		}
	})

	t.Run("the file with the keys of the search is not read", func(t *testing.T) {
		for _, noAsk := range []bool{false, true} {
			c := open(t, Options{NoAsk: noAsk})
			c.free("read", `{"path":"web-search.json"}`)
			if got := c.verdicts(); len(got) != 1 || !strings.HasPrefix(got[0], `{"allow":false`) {
				t.Errorf("verdicts = %q", got)
			}
		}
	})

	t.Run("after the limit of Exa another with a key is proposed", func(t *testing.T) {
		const other = `{"providers":["exa"],"others":["brave"]}`
		// limited ends the last search as the extension tells of the limit
		limited := func(c *client) {
			t.Helper()
			end, _ := json.Marshal(map[string]any{"type": "tool_execution_end", "toolName": "web_search",
				"toolCallId": "llamada-" + strconv.Itoa(len(c.verdicts())), "isError": true,
				"result": map[string]any{"content": "Error: rate limit",
					"details": map[string]any{"queryCount": 1, "successfulQueries": 0, "queryProviders": []any{map[string]any{"providers": []string{"exa"}}}}}})
			records, _ := json.Marshal([]string{string(end)})
			c.send("registros " + hidden(string(records)))
			c.turn()
		}
		c := open(t, Options{Searchers: &fakeSearchers{yes: []string{"exa"}}})
		c.unasked(other, "web_search", query)
		limited(c)
		// without another key it stays
		c.unasked(exa, "web_search", query)
		got := c.asked(other, "web_search", query)
		if s := got.Search; s == nil || s.Searcher != "Brave" || !s.Key {
			t.Errorf("question = %+v", s)
		}
		c.reply(chat.Answer{Confirmed: &no})
		c.unasked(other, "web_search", query)
		limited(c)
		c.asked(other, "web_search", query)
		c.reply(chat.Answer{Confirmed: &yes, Always: true})
		c.unasked(other, "web_search", query)
		if got := c.verdicts(); got[len(got)-1] != `{"allow":true,"search":"brave"}` || got[len(got)-3] != onExa && got[len(got)-4] != onExa {
			t.Errorf("verdicts = %q", got)
		}
	})

	t.Run("the extension tells the searcher and fixes it", testWebSearcher)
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
	const event = { toolCallId: "c", toolName: one.tool ?? "web_search", input: { ...one.input } };
	let request;
	const ctx = {
		cwd: ".",
		model: one.model,
		modelRegistry: { isUsingOAuth: () => false },
		ui: { input: async (_title, text) => { request = text; return JSON.stringify({ allow: true, search: one.fix }); } },
	};
	await handlers.tool_call[0](event, ctx);
	out.push({ search: JSON.parse(request).search ?? null, request, input: event.input });
}
console.log(JSON.stringify(out));
`)
	type searched struct {
		Providers    []string
		Key, Account bool
		Others       []string
	}
	cases := []struct {
		name string
		one  map[string]any
		want *searched
	}{
		{"without anything it is Exa", map[string]any{"fix": "exa"}, &searched{Providers: []string{"exa"}}},
		{"the configured one", map[string]any{"config": map[string]any{"provider": "Brave", "braveApiKey": "clave-secreta"}}, &searched{Providers: []string{"brave"}, Key: true}},
		{"the one of the call", map[string]any{"input": map[string]any{"provider": "tavily, exa"}, "config": map[string]any{"provider": "brave"}}, &searched{Providers: []string{"tavily", "exa"}}},
		{"SearXNG configured", map[string]any{"config": map[string]any{"searxngBaseUrl": "http://x"}}, &searched{Providers: []string{"searxng"}}},
		{"a model of Codex", map[string]any{"model": map[string]any{"provider": "openai-codex"}}, &searched{Providers: []string{"openai"}, Account: true}},
		{"all cannot be told", map[string]any{"input": map[string]any{"provider": "all"}}, &searched{}},
		{"nor a broken config", map[string]any{"config": "{"}, &searched{}},
		{"a renamed tool", map[string]any{"tool": "buscar", "config": map[string]any{"toolNames": map[string]any{"webSearch": "buscar"}}}, &searched{Providers: []string{"exa"}}},
		{"another tool", map[string]any{"tool": "bash"}, nil},
		{"a key for another than the Exa nobody chose", map[string]any{"config": map[string]any{"braveApiKey": "clave-secreta"}}, &searched{Providers: []string{"exa"}, Others: []string{"brave"}}},
		{"not if Exa was chosen", map[string]any{"config": map[string]any{"provider": "exa", "braveApiKey": "clave-secreta"}}, &searched{Providers: []string{"exa"}}},
		{"nor the page of review of one that is not fixed", map[string]any{"input": map[string]any{"provider": "all"}, "config": map[string]any{"workflow": "summary-review"}}, &searched{}},
		{"the curator would swap the searcher", map[string]any{"fix": "exa", "config": map[string]any{"workflow": "summary-review"}}, &searched{Providers: []string{"exa"}}},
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
		fix, _ := c.one["fix"].(string)
		if fix != "" && got[i].Input["provider"] != fix {
			t.Errorf("%s: input %v", c.name, got[i].Input)
		}
	}
	// whether or not the searcher is fixed, the page of review is not opened
	for _, last := range got[len(got)-2:] {
		if last.Input["workflow"] != "none" {
			t.Errorf("workflow: %v", last.Input)
		}
	}
}
