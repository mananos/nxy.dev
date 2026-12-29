package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiTrim checks the trimming of the output of a command in the installed Pi,
// with the provider of testdata: it needs no account and calls no model. It only
// runs on request: NXY_PI_TREE=1.
func TestPiTrim(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := filepath.Abs(filepath.Join("testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	dir, agent := t.TempDir(), t.TempDir()
	s, err := Open(Options{
		Dir: dir, Model: "prueba/prueba", Words: es, Mode: chat.ModeYolo,
		Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
		argv: append(install.Argv(), "--extension", provider),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	c := &client{t: t, s: s}

	// run has the model ask for that command, and returns its step and what the
	// model got back.
	run := func(command string) (chat.Item, string) {
		t.Helper()
		from := len(c.chat.Items)
		input, _ := json.Marshal(map[string]string{"command": command})
		c.send("bash " + string(input))
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				switch e.Type {
				case chat.Question:
					t.Fatalf("%s asked: %+v", command, e.Question)
				case chat.TurnEnded:
					var step chat.Item
					var said []string
					for _, it := range c.chat.Items[from:] {
						switch it.Kind {
						case chat.KindTool:
							step = it
						case chat.KindText:
							said = append(said, it.Text)
						}
					}
					return step, strings.Join(said, "\n")
				}
			case <-timeout:
				t.Fatalf("the turn did not end: %+v", c.events)
			}
		}
	}

	// more lines than Pi hands the model, with the only error at the top, of a
	// command that is known to make noise
	writeFile(t, filepath.Join(dir, "package.json"), `{"scripts":{"test":"node largo.js"}}`)
	writeFile(t, filepath.Join(dir, "largo.js"), `console.log("ERROR primero ZAFIRO"); for (let i = 1; i <= 3000; i++) console.log(i); process.exitCode = 3;`)
	const long = `npm test --silent`
	step, got := run(long)
	if written, _ := commandOf("bash", step.Input); written != long {
		t.Errorf("ran %q", written)
	}
	for _, want := range []string{"ERROR primero ZAFIRO", "3000", "nxy_output", "Command exited with code 3"} {
		if !strings.Contains(got, want) {
			t.Errorf("the model did not get %q: %q", want, got)
		}
	}
	if strings.Contains(got, "\n1500\n") {
		t.Errorf("it was not trimmed: %d bytes", len(got))
	}
	if o := step.Output; o == nil || o.Total != 3001 || !strings.Contains(step.Text, "\n1500\n") {
		t.Errorf("step = %+v, %d bytes", o, len(step.Text))
	}
	if _, got := run("git push --force"); !strings.Contains(got, es.Say("pi.blocked.forced")) {
		t.Errorf("forced push: %q", got)
	}
}
