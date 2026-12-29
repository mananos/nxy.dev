package pi

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// longOutput is that of a command that goes on well after its only error.
func longOutput() string {
	var b strings.Builder
	b.WriteString("ERROR no compila ZAFIRO\n")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "paso %d de la construcción\n", i)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// trimmedGiven is what the model got instead of each output that was trimmed.
func (c *client) trimmedGiven() (out []string) {
	for _, v := range c.verdicts() {
		var reply struct{ Allow, Text any }
		if json.Unmarshal([]byte(v), &reply) == nil && reply.Allow == nil {
			if text, ok := reply.Text.(string); ok {
				out = append(out, text)
			}
		}
	}
	return out
}

// ended is the step of the only command, once the turn ended.
func (c *client) ended(steps ...fakeStep) (chat.Event, chat.Item) {
	c.t.Helper()
	c.run(steps...)
	c.turn()
	for _, e := range c.events {
		if e.Type == chat.ToolEnded {
			for _, it := range c.chat.Items {
				if it.Kind == chat.KindTool && it.ID == e.ID {
					return e, it
				}
			}
		}
	}
	c.t.Fatalf("no step: %+v", c.events)
	return chat.Event{}, chat.Item{}
}

const build = `{"command":"make"}`

func TestTrimmed(t *testing.T) {
	yolo := Options{Mode: chat.ModeYolo}
	long := longOutput()
	noteID := regexp.MustCompile(`nxy_output[^"]*"([0-9a-f]+)"`)

	t.Run("the model gets it trimmed and the person the whole of it", func(t *testing.T) {
		c := open(t, yolo)
		e, it := c.ended(step("bash", build, long, false))
		given := c.trimmedGiven()
		if len(given) != 1 || !strings.Contains(given[0], "ZAFIRO") || !strings.Contains(given[0], "paso 300 ") ||
			strings.Contains(given[0], "paso 150 ") || !noteID.MatchString(given[0]) {
			t.Fatalf("given = %q", given)
		}
		if e.Text != long || it.Text != long {
			t.Errorf("the step has %d and %d bytes, want %d", len(e.Text), len(it.Text), len(long))
		}
		o := e.Output
		if o == nil || o.Total != 301 || o.Read <= 0 || o.Read >= 301 || !slices.Equal(o.Shown, []string{"ERROR no compila ZAFIRO"}) {
			t.Fatalf("output = %+v", o)
		}
		if it.Output == nil || it.Output.Read != o.Read {
			t.Errorf("item = %+v", it.Output)
		}
	})

	for name, one := range map[string]struct {
		o    Options
		step fakeStep
	}{
		"a short one":                  {yolo, step("bash", build, "ERROR uno\nlisto", false)},
		"one asked to be read":         {yolo, step("bash", `{"command":"cat app.log"}`, long, false)},
		"a failure without an error":   {yolo, step("bash", build, strings.ReplaceAll(long, "ERROR no compila", "nada")+"\n\nCommand exited with code 1", true)},
		"with the trimming turned off": {Options{Mode: chat.ModeYolo, Trim: func() bool { return false }}, step("bash", build, long, false)},
		"one of a file too big":        {yolo, fakeStep{Tool: "bash", Input: json.RawMessage(build), Out: long, File: "no-existe.log"}},
	} {
		t.Run("is left whole: "+name, func(t *testing.T) {
			c := open(t, one.o)
			e, it := c.ended(one.step)
			if got := c.trimmedGiven(); len(got) != 0 {
				t.Errorf("given = %q", got)
			}
			if e.Text != one.step.Out || e.Output != nil || it.Output != nil {
				t.Errorf("event = %d bytes, %+v", len(e.Text), e.Output)
			}
		})
	}

	t.Run("a failure keeps its exit code", func(t *testing.T) {
		c := open(t, yolo)
		e, _ := c.ended(step("bash", build, long+"\n\nCommand exited with code 7", true))
		given := c.trimmedGiven()
		if len(given) != 1 || !strings.HasSuffix(given[0], "\n\nCommand exited with code 7") || !strings.Contains(given[0], "ZAFIRO") {
			t.Fatalf("given = %q", given)
		}
		if !e.Failed || e.Output == nil || e.Output.Total != 301 || !strings.HasSuffix(e.Text, "Command exited with code 7") {
			t.Errorf("event = %+v", e.Output)
		}
	})

	t.Run("what Pi cut is read from its file", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "pi-bash-1.log")
		writeFile(t, file, long+"\n")
		cut := "paso 299 de la construcción\npaso 300 de la construcción\n\n[Showing lines 300-301 of 301. Full output: " + file + "]\n\nCommand exited with code 2"
		c := open(t, yolo)
		e, _ := c.ended(fakeStep{Tool: "bash", Input: json.RawMessage(build), Out: cut, Failed: true, File: file})
		given := c.trimmedGiven()
		if len(given) != 1 || !strings.Contains(given[0], "ZAFIRO") || !strings.Contains(given[0], "Command exited with code 2") {
			t.Fatalf("given = %q", given)
		}
		if e.Output == nil || e.Output.Total != 301 || e.Text != long+"\n\nCommand exited with code 2" {
			t.Errorf("event = %+v, %d bytes", e.Output, len(e.Text))
		}
	})

	t.Run("what Pi cut and cannot be trimmed keeps its first errors", func(t *testing.T) {
		for name, n := range map[string]int{"it fits": 900, "it is too much": 9000} {
			t.Run(name, func(t *testing.T) {
				lines := make([]string, n)
				for i := range lines {
					lines[i] = fmt.Sprintf("src/a%d.ts(3,5): error TS2322: Type 'A%d' is not assignable to type 'number'.", i, i)
				}
				all := strings.Join(lines, "\n")
				file := filepath.Join(t.TempDir(), "pi-bash-1.log")
				writeFile(t, file, all+"\n")
				c := open(t, yolo)
				e, _ := c.ended(fakeStep{Tool: "bash", Input: json.RawMessage(build), Out: lines[n-1] + "\n\nCommand exited with code 2", Failed: true, File: file})
				given := c.trimmedGiven()
				if len(given) != 1 || !strings.HasPrefix(given[0], lines[0]+"\n") || !strings.Contains(given[0], lines[n-1]) ||
					!strings.HasSuffix(given[0], "\n\nCommand exited with code 2") || len(given[0]) > maxTrimmed+maxTrimmed/20 {
					t.Fatalf("%d answers", len(given))
				}
				if fits := n == 900; fits != !noteID.MatchString(given[0]) {
					t.Errorf("the note is there: %v", !fits)
				}
				if e.Output == nil || e.Output.Total != n || e.Text != all+"\n\nCommand exited with code 2" {
					t.Errorf("event = %+v, %d bytes", e.Output, len(e.Text))
				}
			})
		}
	})

	// kept trims the long output and returns the name nxy_output knows it by.
	kept := func(t *testing.T) (*client, string) {
		t.Helper()
		c := open(t, yolo)
		c.run(step("bash", build, long, false))
		c.turn()
		given := c.trimmedGiven()
		if len(given) != 1 || noteID.FindStringSubmatch(given[0]) == nil {
			t.Fatalf("given = %q", given)
		}
		return c, noteID.FindStringSubmatch(given[0])[1]
	}
	read := func(t *testing.T, c *client, input string) memoryReply {
		t.Helper()
		c.send("memoria nxy_output " + input)
		c.turn()
		return c.given()
	}

	t.Run("nxy_output gives it whole or a part", func(t *testing.T) {
		c, name := kept(t)
		if got := read(t, c, `{"id":"`+name+`"}`); got.Failed || got.Text != long {
			t.Errorf("whole = %v, %d bytes", got.Failed, len(got.Text))
		}
		got := read(t, c, `{"id":"`+name+`","from":100,"to":101}`)
		if got.Failed || !strings.HasSuffix(got.Text, "\npaso 99 de la construcción\npaso 100 de la construcción") ||
			strings.Contains(got.Text, "paso 101 ") || !strings.Contains(got.Text, "301") {
			t.Errorf("part = %+v", got)
		}
		if got := read(t, c, `{"id":"`+name+`","from":900}`); !got.Failed || !strings.Contains(got.Text, "301") {
			t.Errorf("past the end = %+v", got)
		}
	})

	t.Run("nxy_output says to run again what is not kept", func(t *testing.T) {
		c := open(t, yolo)
		if got := read(t, c, `{"id":"00000000"}`); !got.Failed || got.Text != es.Say("pi.trim.gone") || got.Text == "pi.trim.gone" {
			t.Errorf("given = %+v", got)
		}
	})

	t.Run("what is kept is bounded", func(t *testing.T) {
		var k keptOutputs
		big := strings.Repeat("x", maxKept/2+1)
		k.add("a", big)
		k.add("b", big)
		if _, ok := k.get("a"); ok {
			t.Error("the oldest one is still there")
		}
		if _, ok := k.get("b"); !ok {
			t.Error("the newest one is gone")
		}
		for i := range maxKeptOutputs + 1 {
			k.add(fmt.Sprint(i), "x")
		}
		if len(k.names) > maxKeptOutputs || len(k.byName) != len(k.names) {
			t.Errorf("%d names, %d outputs", len(k.names), len(k.byName))
		}
	})

	t.Run("nxy_output runs without asking and without review", func(t *testing.T) {
		for _, mode := range []chat.Mode{chat.ModeManual, chat.ModeAuto} {
			c := open(t, Options{Mode: mode})
			c.free(outputTool, `{"id":"00000000"}`)
			if got := c.lastVerdict(); !got.Allow || got.Review != nil {
				t.Errorf("%s: %+v", mode, got)
			}
		}
	})

	t.Run("nxy_output that gets nowhere is noticed", func(t *testing.T) {
		c := open(t, yolo)
		one := step(outputTool, `{"id":"00000000"}`, "nada", false)
		c.run(one, one, one, one)
		c.stuckAsked()
	})

	t.Run("it is declared with few bytes", func(t *testing.T) {
		var tools []struct{ Name string }
		if err := json.Unmarshal(saveTools, &tools); err != nil || len(tools) != 2 || tools[0].Name != outputTool || tools[1].Name != locateTool {
			t.Fatalf("save.json = %+v, %v", tools, err)
		}
		if len(saveTools) > 730 {
			t.Errorf("save.json is %d bytes", len(saveTools))
		}
	})

	t.Run("the extension sends the output of a command", testTrimExtension)
}

func testTrimExtension(t *testing.T) {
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
const handlers = [];
(await import("./nxy.mts")).default({
	registerTool() {},
	registerCommand() {},
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on(name, handler) { if (name === "tool_result") handlers.push(handler); },
});
const run = async (event, answer) => {
	const asked = [];
	const ctx = { cwd: ".", ui: { input: async (title, body) => { asked.push([title, JSON.parse(body)]); return answer; } } };
	const result = await handlers[0](event, ctx);
	console.log(JSON.stringify({ asked, result: result ?? null }));
};
const bash = {
	toolName: "bash", toolCallId: "c1", input: { command: "make" }, isError: true,
	content: [{ type: "text", text: "uno" }], details: { fullOutputPath: "entera.log" },
};
await run(bash, '{"text":"corta"}');
await run(bash, undefined);
await run(bash, "no es json");
await run({ ...bash, parentToolCallId: "c0" }, '{"text":"corta"}');
`)
	out, err := exec.Command(node, filepath.Join(dir, "probar.mjs")).Output()
	if err != nil {
		t.Fatal(err)
	}
	asked := `"asked":[["nxy:recorte",{"id":"c1","input":{"command":"make"},"output":"uno","failed":true,"file":"entera.log"}]]`
	want := []string{
		`{` + asked + `,"result":{"content":[{"type":"text","text":"corta"}]}}`,
		`{` + asked + `,"result":null}`,
		`{` + asked + `,"result":null}`,
		`{"asked":[],"result":null}`,
	}
	if got := strings.Split(strings.TrimSpace(string(out)), "\n"); !slices.Equal(got, want) {
		t.Errorf("got %s\nwant %s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	_ = os.Remove(filepath.Join(dir, "probar.mjs"))
}

// TestTrimmedKeptOnResume: nxy_output gives, in a chat that is gone on with, the
// outputs that were saved with it.
func TestTrimmedKeptOnResume(t *testing.T) {
	yolo := Options{Mode: chat.ModeYolo}
	long := longOutput()
	first := open(t, yolo)
	e, _ := first.ended(step("bash", build, long, false))
	if e.Output == nil || e.Output.ID == "" || !strings.Contains(strings.Join(first.trimmedGiven(), ""), e.Output.ID) {
		t.Fatalf("output = %+v", e.Output)
	}
	yolo.Outputs = []chat.Kept{{ID: e.Output.ID, Text: e.Text}}
	c := open(t, yolo)
	c.send(`memoria nxy_output {"id":"` + e.Output.ID + `"}`)
	c.turn()
	if got := c.given(); got.Failed || got.Text != long {
		t.Errorf("given = %v, %d bytes", got.Failed, len(got.Text))
	}
}
