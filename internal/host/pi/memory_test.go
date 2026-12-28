package pi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// fakeMemory keeps what is saved in it; with broken set the base fails.
type fakeMemory struct {
	mu      sync.Mutex
	learned []string
	rules   []string
	broken  error
}

func (m *fakeMemory) Learn(_ context.Context, text string, files []string) (memory.Learning, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.broken != nil {
		return memory.Learning{}, m.broken
	}
	m.learned = append(m.learned, strings.Join(append([]string{text}, files...), "|"))
	return memory.Learning{Short: "A7", Text: text}, nil
}

func (m *fakeMemory) Draft(text, question string) (string, string, error) {
	if len(text) > 500 {
		return "", "", errors.New("demasiado larga")
	}
	return strings.TrimSpace(text), strings.TrimSpace(question), nil
}

func (m *fakeMemory) Rule(_ context.Context, text, question string) (memory.Rule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.broken != nil {
		return memory.Rule{}, m.broken
	}
	m.rules = append(m.rules, text+"|"+question)
	return memory.Rule{Short: "K3", Text: text}, nil
}

func (m *fakeMemory) Recall(_ context.Context, query string) ([]memory.Hit, error) {
	if m.broken != nil {
		return nil, m.broken
	}
	if query == "nada" {
		return nil, nil
	}
	return []memory.Hit{{Short: "K1", Text: "los montos van\nen centavos"}, {Short: "A2", Text: "la cola"}}, nil
}

func (m *fakeMemory) saved() (learned, rules []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.learned), slices.Clone(m.rules)
}

// tool is the last step of the chat.
func (c *client) tool() chat.Item {
	c.t.Helper()
	for _, it := range slices.Backward(c.chat.Items) {
		if it.Kind == chat.KindTool {
			return it
		}
	}
	c.t.Fatalf("no tool: %+v", c.chat.Items)
	return chat.Item{}
}

// memorize has the fake run a tool of the memory that asks nothing.
func (c *client) memorize(tool, input string) chat.Item {
	c.t.Helper()
	before := c.count(chat.Question)
	c.send("memoria " + tool + " " + input)
	c.turn()
	if c.count(chat.Question) != before {
		c.t.Errorf("%s %s asked: %+v", tool, input, c.events)
	}
	return c.tool()
}

// propose has the fake propose a rule, and returns the question it opens.
func (c *client) propose(input string) chat.Item {
	c.t.Helper()
	c.send("memoria nxy_rule " + input)
	c.until(ofType(chat.Question))
	return c.question(c.lastQuestion())
}

func TestMemoryTools(t *testing.T) {
	yes, no := true, false
	const rule = `{"text":"  los montos van en centavos ","question":"¿en qué van los montos?"}`

	t.Run("a learning is saved without asking", func(t *testing.T) {
		m := &fakeMemory{}
		c := open(t, Options{Memory: m})
		it := c.memorize("nxy_learn", `{"text":"la cola se vacia sola","files":["a.go"]}`)
		if learned, _ := m.saved(); !slices.Equal(learned, []string{"la cola se vacia sola|a.go"}) {
			t.Errorf("learned = %q", learned)
		}
		if it.Failed || it.Action != chat.ActionNote || !strings.Contains(it.Text, "A7") {
			t.Errorf("tool = %+v", it)
		}
	})

	for name, noAsk := range map[string]bool{"": false, " with --no-ask": true} {
		t.Run("a rule is saved with a yes"+name, func(t *testing.T) {
			m := &fakeMemory{}
			c := open(t, Options{Memory: m, Mode: unasked(noAsk)})
			q := c.propose(rule)
			if q.Question.Kind != chat.AskConfirm || !strings.Contains(q.Question.Title, "regla") ||
				!strings.HasPrefix(q.Question.Message, "los montos van en centavos\n") ||
				!strings.Contains(q.Question.Message, "¿en qué van los montos?") {
				t.Errorf("question = %+v", q.Question)
			}
			if _, rules := m.saved(); len(rules) != 0 {
				t.Fatalf("saved before the answer: %q", rules)
			}
			c.answer(q.ID, chat.Answer{Confirmed: &yes})
			c.turn()
			if _, rules := m.saved(); !slices.Equal(rules, []string{"los montos van en centavos|¿en qué van los montos?"}) {
				t.Errorf("rules = %q", rules)
			}
			if it := c.tool(); it.Failed || it.Action != chat.ActionNote || !strings.Contains(it.Text, "K3") {
				t.Errorf("tool = %+v", it)
			}
		})
	}

	// without a terminal the question is cancelled, as with Esc
	for name, a := range map[string]chat.Answer{"no": {Confirmed: &no}, "cancelled": {Cancelled: true}, "nothing": {}} {
		t.Run("a rule answered "+name+" leaves nothing", func(t *testing.T) {
			m := &fakeMemory{}
			c := open(t, Options{Memory: m, Mode: chat.ModeYolo})
			c.answer(c.propose(rule).ID, a)
			c.turn()
			if _, rules := m.saved(); len(rules) != 0 {
				t.Errorf("rules = %q", rules)
			}
			if it := c.tool(); !it.Failed || !strings.Contains(it.Text, "no se guardó") {
				t.Errorf("tool = %+v", it)
			}
		})
	}

	t.Run("a stop leaves a rule unsaved", func(t *testing.T) {
		m := &fakeMemory{}
		c := open(t, Options{Memory: m})
		c.propose(rule)
		c.s.Stop()
		c.turn()
		if _, rules := m.saved(); len(rules) != 0 {
			t.Errorf("rules = %q", rules)
		}
	})

	t.Run("a rule that does not fit is not asked about", func(t *testing.T) {
		m := &fakeMemory{}
		c := open(t, Options{Memory: m})
		it := c.memorize("nxy_rule", `{"text":"`+strings.Repeat("x", 501)+`","question":"q"}`)
		if !it.Failed || !strings.Contains(it.Text, "demasiado larga") {
			t.Errorf("tool = %+v", it)
		}
	})

	t.Run("the model is told when the base fails", func(t *testing.T) {
		m := &fakeMemory{broken: errors.New("disco lleno")}
		c := open(t, Options{Memory: m})
		for _, call := range [][2]string{{"nxy_learn", `{"text":"x"}`}, {"nxy_recall", `{"query":"x"}`}} {
			if it := c.memorize(call[0], call[1]); !it.Failed || !strings.Contains(it.Text, "disco lleno") {
				t.Errorf("%s = %+v", call[0], it)
			}
		}
		c.answer(c.propose(rule).ID, chat.Answer{Confirmed: &yes})
		c.turn()
		if it := c.tool(); !it.Failed || !strings.Contains(it.Text, "disco lleno") {
			t.Errorf("nxy_rule = %+v", it)
		}
	})

	t.Run("a search gives an entry by row", func(t *testing.T) {
		c := open(t, Options{Memory: &fakeMemory{}})
		it := c.memorize("nxy_recall", `{"query":"montos"}`)
		if it.Failed || it.Action != chat.ActionSearch || it.Text != "K1: los montos van en centavos\nA2: la cola" {
			t.Errorf("tool = %+v", it)
		}
		if it := c.memorize("nxy_recall", `{"query":"nada"}`); it.Failed || !strings.Contains(it.Text, "No hay nada") {
			t.Errorf("tool = %+v", it)
		}
	})

	t.Run("the three tools ask for no common permission", func(t *testing.T) {
		c := open(t, Options{Memory: &fakeMemory{}})
		for _, tool := range []string{"nxy_learn", "nxy_rule", "nxy_recall"} {
			// naming a file with keys is not opening it
			c.free(tool, `{"text":"las claves van en .env","question":"q","query":".env"}`)
		}
		if got := c.verdicts(); !slices.Equal(got, []string{allowed, allowed, allowed}) {
			t.Errorf("verdicts = %q", got)
		}
	})

	t.Run("without memory there are no tools of it", func(t *testing.T) {
		c := open(t, Options{})
		c.answerAsk("nxy_learn", `{"text":"x"}`, chat.Answer{Confirmed: &no})
		if it := c.memorize("nxy_learn", `{"text":"x"}`); !it.Failed {
			t.Errorf("tool = %+v", it)
		}
		for _, e := range c.received() {
			if e.Argv != nil && (strings.Contains(e.Tools, "nxy_learn") || strings.Contains(e.Tools, "nxy_recall")) {
				t.Errorf("NXY_TOOLS = %q", e.Tools)
			}
		}
	})

	t.Run("the tools are short, and the same in every Pi", func(t *testing.T) {
		if len(memoryTools) > 1500 {
			t.Errorf("tools.json is %d bytes", len(memoryTools))
		}
		var tools []struct {
			Name, Description string
			Parameters        struct{ Type string }
		}
		if err := json.Unmarshal(memoryTools, &tools); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range tools {
			names = append(names, tool.Name)
			if tool.Description == "" || tool.Parameters.Type != "object" {
				t.Errorf("%+v", tool)
			}
		}
		if !slices.Equal(names, []string{"nxy_learn", "nxy_rule", "nxy_recall"}) {
			t.Errorf("names = %q", names)
		}
		c := open(t, Options{Memory: &fakeMemory{}})
		c.memorize("nxy_learn", `{"text":"x"}`)
		if err := c.s.Restart(); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range c.received() {
			if e.Argv != nil {
				got = append(got, e.Tools)
			}
		}
		if len(got) != 2 || got[0] == "" || got[0] != got[1] {
			t.Errorf("NXY_TOOLS = %q", got)
		}
	})

	t.Run("the extension registers them and believes only a clear answer", testMemoryExtension)
}

func testMemoryExtension(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sin node")
	}
	v, err := exec.Command(node, "--version").Output()
	if err != nil || version.Compare(strings.TrimPrefix(strings.TrimSpace(string(v)), "v"), "22.19.0") < 0 {
		t.Skipf("node %s no lee TypeScript", v)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "nxy.mts"), string(extensionSource))
	module := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
	writeFile(t, filepath.Join(module, "package.json"), `{"type":"module","main":"index.js"}`)
	writeFile(t, filepath.Join(module, "index.js"), `export const getAgentDir = () => "sin-carpeta";`)
	writeFile(t, filepath.Join(dir, "probar.mjs"), `
const order = [];
const tools = {};
(await import("./nxy.mts")).default({
	registerTool(tool) { order.push(tool.name); tools[tool.name] = tool; },
	registerCommand(name) { order.push(name); },
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on() {},
});
const out = { order, results: [] };
for (const [name, answer] of [
	["nxy_learn", JSON.stringify({ text: "guardado" })],
	["nxy_learn", JSON.stringify({ text: "no se pudo", failed: true })],
	["nxy_learn", undefined],
	["nxy_rule", "roto"],
	["nxy_recall", undefined],
]) {
	if (!tools[name]) break;
	let asked;
	const ctx = { cwd: ".", ui: { input: async (title, request) => { asked = [title, JSON.parse(request)]; return answer; } } };
	try {
		const result = await tools[name].execute("1", { text: "x" }, undefined, undefined, ctx);
		out.results.push({ said: result.content[0].text, asked });
	} catch (error) {
		out.results.push({ thrown: error.message });
	}
}
console.log(JSON.stringify(out));
`)
	run := func(tools string) (got struct {
		Order   []string
		Results []struct {
			Said, Thrown string
			Asked        []any
		}
	}) {
		t.Helper()
		cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
		cmd.Env = append(os.Environ(), "NXY_TOOLS="+tools, "NXY_WORDS="+extensionWords(es))
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		return got
	}
	got := run(string(memoryTools))
	want := []string{"nxy-providers", "nxy_learn", "nxy_rule", "nxy_recall", "nxy-permissions"}
	if !slices.Equal(got.Order, want) || len(got.Results) != 5 {
		t.Fatalf("got %+v", got)
	}
	r := got.Results
	if r[0].Said != "guardado" || len(r[0].Asked) != 2 || r[0].Asked[0] != "nxy:memoria" {
		t.Errorf("saved: %+v", r[0])
	}
	if r[1].Thrown != "no se pudo" {
		t.Errorf("failed: %+v", r[1])
	}
	for i, want := range map[int]string{2: "no se guardó", 3: "no se guardó", 4: "no se pudo buscar"} {
		if !strings.Contains(r[i].Thrown, want) || r[i].Said != "" {
			t.Errorf("without a clear answer: %+v", r[i])
		}
	}
	if got := run(""); !slices.Equal(got.Order, []string{"nxy-providers", "nxy-permissions"}) {
		t.Errorf("without memory: %q", got.Order)
	}
}
