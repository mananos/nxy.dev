package pi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

const twoOptions = `{"question":"¿Qué cola?","options":[{"label":"en memoria","about":"se pierde al salir"},{"label":"en disco","about":"queda"}]}`

// put has the fake run nxy_ask, and returns the question it opens.
func (c *client) put(input string) chat.Item {
	c.t.Helper()
	c.send("memoria nxy_ask " + input)
	c.until(ofType(chat.Question))
	return c.question(c.lastQuestion())
}

// given is what the model last got of a tool of nxy.
func (c *client) given() (reply memoryReply) {
	c.t.Helper()
	all := c.verdicts()
	if len(all) == 0 || json.Unmarshal([]byte(all[len(all)-1]), &reply) != nil {
		c.t.Fatalf("replies = %q", all)
	}
	return reply
}

// noStep fails if a tool is a step of the chat.
func (c *client) noStep() {
	c.t.Helper()
	for _, it := range c.chat.Items {
		if it.Kind == chat.KindTool {
			c.t.Errorf("a step of the tool: %+v", it)
		}
	}
}

func TestAskTool(t *testing.T) {
	for name, o := range map[string]Options{
		"without memory": {},
		"with memory":    {Memory: &fakeMemory{}},
		"with --no-ask":  {Mode: chat.ModeYolo},
	} {
		t.Run("the chosen option reaches the model "+name, func(t *testing.T) {
			c := open(t, o)
			q := c.put(twoOptions).Question
			if q.Kind != chat.AskSelect || !q.Own || q.Title != "¿Qué cola?" ||
				!slices.Equal(q.Options, []string{"en memoria", "en disco"}) ||
				!slices.Equal(q.About, []string{"se pierde al salir", "queda"}) {
				t.Errorf("question = %+v", q)
			}
			c.answer(c.lastQuestion(), chat.Answer{Value: "en disco"})
			c.turn()
			if got := c.given(); got.Failed || !strings.Contains(got.Text, "en disco") {
				t.Errorf("given = %+v", got)
			}
			if n := c.count(chat.Question); n != 1 {
				t.Errorf("%d questions: a permission was asked", n)
			}
			c.noStep()
		})
	}

	t.Run("what was written reaches the model", func(t *testing.T) {
		c := open(t, Options{})
		c.put(twoOptions)
		c.answer(c.lastQuestion(), chat.Answer{Value: "en una base aparte"})
		c.turn()
		if got := c.given(); got.Failed || !strings.Contains(got.Text, "en una base aparte") || !strings.Contains(got.Text, "sus palabras") {
			t.Errorf("given = %+v", got)
		}
	})

	for name, a := range map[string]chat.Answer{"cancelled": {Cancelled: true}, "empty": {}} {
		t.Run("a question "+name+" has no answer", func(t *testing.T) {
			c := open(t, Options{})
			c.put(twoOptions)
			c.answer(c.lastQuestion(), a)
			c.turn()
			if got := c.given(); !got.Failed || !strings.Contains(got.Text, "no contestó") {
				t.Errorf("given = %+v", got)
			}
		})
	}

	t.Run("a stop leaves it without answer", func(t *testing.T) {
		c := open(t, Options{})
		c.put(twoOptions)
		c.s.Stop()
		c.turn()
		if got := c.given(); !got.Failed || !strings.Contains(got.Text, "no contestó") {
			t.Errorf("given = %+v", got)
		}
	})

	const option = `{"label":"a","about":"b"}`
	for name, input := range map[string]string{
		"no question":   `{"options":[` + option + `,{"label":"c"}]}`,
		"one option":    `{"question":"q","options":[` + option + `]}`,
		"five options":  `{"question":"q","options":[{"label":"1"},{"label":"2"},{"label":"3"},{"label":"4"},{"label":"5"}]}`,
		"an empty one":  `{"question":"q","options":[` + option + `,{"label":" "}]}`,
		"a repeated":    `{"question":"q","options":[` + option + `,` + option + `]}`,
		"another shape": `{"question":"q","options":["a","b"]}`,
	} {
		t.Run("an input with "+name+" fails", func(t *testing.T) {
			c := open(t, Options{})
			c.send("memoria nxy_ask " + input)
			c.turn()
			if got := c.given(); !got.Failed || !strings.Contains(got.Text, "2 a 4") {
				t.Errorf("given = %+v", got)
			}
			if c.count(chat.Question) != 0 {
				t.Errorf("it asked: %+v", c.events)
			}
		})
	}

	t.Run("it goes in every Pi, short, with or without memory", func(t *testing.T) {
		if len(workTools) > 1500 {
			t.Errorf("work.json is %d bytes", len(workTools))
		}
		for _, o := range []Options{{}, {Memory: &fakeMemory{}}} {
			c := open(t, o)
			c.put(twoOptions)
			c.answer(c.lastQuestion(), chat.Answer{Value: "en disco"})
			c.turn()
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
			if len(got) != 2 || got[0] != got[1] {
				t.Fatalf("NXY_TOOLS = %q", got)
			}
			var tools []struct {
				Name, Description string
				Parameters        struct{ Type string }
			}
			if err := json.Unmarshal([]byte(got[0]), &tools); err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tool := range tools {
				names = append(names, tool.Name)
				if tool.Description == "" || tool.Parameters.Type != "object" {
					t.Errorf("%+v", tool)
				}
			}
			want := []string{"nxy_ask", "nxy_tasks", "nxy_output", "nxy_locate"}
			if o.Memory != nil {
				want = append(want, "nxy_learn", "nxy_rule", "nxy_recall")
			}
			if !slices.Equal(names, want) {
				t.Errorf("names = %q, want %q", names, want)
			}
		}
	})

	t.Run("the extension says when there is no clear answer", testAskExtension)
}

func testAskExtension(t *testing.T) {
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
const tools = {};
(await import("./nxy.mts")).default({
	registerTool(tool) { tools[tool.name] = tool; },
	registerCommand() {},
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on() {},
});
try {
	await tools.nxy_ask.execute("1", {}, undefined, undefined, { cwd: ".", ui: { input: async () => undefined } });
	console.log("done");
} catch (error) {
	console.log(error.message);
}
`)
	cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
	cmd.Env = append(os.Environ(), "NXY_TOOLS="+string(workTools), "NXY_WORDS="+extensionWords(es))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != es.Say("pi.ask.unanswered") || got == "pi.ask.unanswered" {
		t.Errorf("got %q", got)
	}
}

func TestTasks(t *testing.T) {
	const list = `{"tasks":[{"text":"Sumar la cantidad","state":"done"},{"text":" Probar\nel envío ","state":"in_progress"},{"text":"El README","state":"pending"}]}`

	for name, o := range map[string]Options{"without memory": {}, "with memory": {Memory: &fakeMemory{}}, "with --no-ask": {Mode: chat.ModeYolo}} {
		t.Run("the list is kept and the model told "+name, func(t *testing.T) {
			c := open(t, o)
			c.send("memoria nxy_tasks " + list)
			c.turn()
			want := []chat.Task{{Text: "Sumar la cantidad", State: chat.TaskDone},
				{Text: "Probar el envío", State: chat.TaskActive}, {Text: "El README", State: chat.TaskPending}}
			if !slices.Equal(c.chat.Tasks, want) {
				t.Errorf("tasks = %+v", c.chat.Tasks)
			}
			if got := c.given(); got.Failed || !strings.Contains(got.Text, "1 de 3") || !strings.Contains(got.Text, "Probar el envío") {
				t.Errorf("given = %+v", got)
			}
			if c.count(chat.Question) != 0 {
				t.Errorf("it asked: %+v", c.events)
			}
			c.noStep()
		})
	}

	const task = `{"text":"a","state":"pending"}`
	for name, input := range map[string]string{
		"no tasks":        `{"tasks":[]}`,
		"too many":        `{"tasks":[` + strings.Repeat(task+",", 20) + task + `]}`,
		"an empty one":    `{"tasks":[{"text":" ","state":"pending"}]}`,
		"a long one":      `{"tasks":[{"text":"` + strings.Repeat("ñ", 101) + `","state":"pending"}]}`,
		"another state":   `{"tasks":[{"text":"a","state":"later"}]}`,
		"two in progress": `{"tasks":[{"text":"a","state":"in_progress"},{"text":"b","state":"in_progress"}]}`,
		"another shape":   `{"tasks":["a"]}`,
	} {
		t.Run("a list with "+name+" fails", func(t *testing.T) {
			c := open(t, Options{})
			c.send("memoria nxy_tasks " + input)
			c.turn()
			if got := c.given(); !got.Failed || !strings.Contains(got.Text, "20") {
				t.Errorf("given = %+v", got)
			}
			if c.chat.Tasks != nil {
				t.Errorf("tasks = %+v", c.chat.Tasks)
			}
		})
	}
}
