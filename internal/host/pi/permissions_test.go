package pi

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// ask sends a message that makes the fake ask permission for a tool call.
func (c *client) ask(tool, input string) {
	c.t.Helper()
	c.send("permiso " + tool + " " + input)
}

// lastQuestion is the id of the last question asked.
func (c *client) lastQuestion() string {
	c.t.Helper()
	for _, e := range slices.Backward(c.events) {
		if e.Type == chat.Question {
			return e.ID
		}
	}
	c.t.Fatalf("no question: %+v", c.events)
	return ""
}

// verdicts are the values the fake received for its permission requests.
func (c *client) verdicts() []string {
	var out []string
	for _, e := range c.received() {
		if e.Type == "extension_ui_response" && e.Value != nil {
			out = append(out, *e.Value)
		}
	}
	return out
}

// turn waits for the running turn to end.
func (c *client) turn() {
	c.t.Helper()
	c.until(ofType(chat.TurnEnded))
}

// answerAsk asks, answers the question and waits for the end of the turn.
func (c *client) answerAsk(tool, input string, a chat.Answer) {
	c.t.Helper()
	c.ask(tool, input)
	c.until(ofType(chat.Question))
	c.answer(c.lastQuestion(), a)
	c.turn()
}

// free asks and expects no question at all.
func (c *client) free(tool, input string) {
	c.t.Helper()
	before := c.count(chat.Question)
	c.ask(tool, input)
	c.turn()
	if c.count(chat.Question) != before {
		c.t.Errorf("%s %s asked again: %+v", tool, input, c.events)
	}
}

const (
	allowed = `{"allow":true}`
	ls      = `{"command":"ls"}`
	// refused is a no without a reason: the sentence is whole
	refused = `{"allow":false,"reason":"La persona no dio permiso para usar esta herramienta"}`
)

func TestPermissions(t *testing.T) {
	yes, no := true, false

	t.Run("the extension is written and passed to Pi", func(t *testing.T) {
		c := open(t, Options{})
		c.send("hola")
		var argv []string
		for _, e := range c.received() {
			if e.Argv != nil {
				argv = e.Argv
			}
		}
		i := slices.Index(argv, "--extension")
		if i < 0 || i+1 >= len(argv) {
			t.Fatalf("argv = %q", argv)
		}
		got, err := os.ReadFile(argv[i+1])
		if err != nil || !bytes.Equal(got, extensionSource) {
			t.Errorf("extension at %s: %v", argv[i+1], err)
		}
		if home := os.Getenv("NXY_HOME"); !filepath.IsAbs(argv[i+1]) || !bytes.HasPrefix([]byte(argv[i+1]), []byte(filepath.Clean(home))) {
			t.Errorf("extension at %s, out of %s", argv[i+1], home)
		}
	})

	t.Run("yes", func(t *testing.T) {
		c := open(t, Options{})
		c.answerAsk("bash", ls, chat.Answer{Confirmed: &yes})
		id := c.lastQuestion()
		it := c.question(id)
		want := chat.Ask{Kind: chat.AskPermission, Tool: "llamada-1", Title: "bash", Message: "ls", Covers: chat.CoversCommand}
		if !reflect.DeepEqual(*it.Question, want) {
			t.Errorf("question = %+v", *it.Question)
		}
		if it.Open || !reflect.DeepEqual(*it.Answer, chat.Answer{Confirmed: &yes}) {
			t.Errorf("answer = %+v", it.Answer)
		}
		// only that once
		c.answerAsk("bash", ls, chat.Answer{Confirmed: &yes})
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed, allowed}) {
			t.Errorf("verdicts = %q", got)
		}
	})

	t.Run("yes in this chat", func(t *testing.T) {
		c := open(t, Options{})
		c.answerAsk("bash", ls, chat.Answer{Confirmed: &yes, Always: true})
		c.free("bash", ls)
		c.answerAsk("bash", `{"command":"ls -a"}`, chat.Answer{Confirmed: &no})
		c.answerAsk("edit", `{"path":"a"}`, chat.Answer{Confirmed: &yes, Always: true})
		c.free("write", `{"path":"b"}`)
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed, allowed, refused, allowed, allowed}) {
			t.Errorf("verdicts = %q", got)
		}
	})

	t.Run("the question says what a yes for the chat covers", func(t *testing.T) {
		c := open(t, Options{})
		dir, err := realFile(c.s.opts.Dir)
		if err != nil {
			t.Fatal(err)
		}
		out, err := realFile(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(out, "fuera.go")
		input := string(pathInput(outside))
		// asked answers the question and reports what it said it covers
		asked := func(tool, input string, covers chat.Covers, file string) {
			t.Helper()
			c.answerAsk(tool, input, chat.Answer{Confirmed: &yes, Always: true})
			q := c.question(c.lastQuestion()).Question
			if q.Covers != covers || q.File != file {
				t.Errorf("%s %s: covers %q, file %q, want %q, %q", tool, input, q.Covers, q.File, covers, file)
			}
		}
		asked("edit", `{"path":"a"}`, chat.CoversProject, filepath.Join(dir, "a"))
		c.free("write", `{"path":"sub/b"}`)
		// a yes inside does not cover what is outside
		asked("edit", input, chat.CoversFile, outside)
		c.free("write", input)
		asked("write", string(pathInput(filepath.Join(out, "otro.go"))), chat.CoversFile, filepath.Join(out, "otro.go"))
		asked("bash", ls, chat.CoversCommand, "")
		asked("web", `{}`, chat.CoversCall, "")
		// without a path a yes for the chat is only a yes
		asked("edit", `{}`, chat.CoversOnce, "")
		if a := c.question(c.lastQuestion()).Answer; a.Always {
			t.Errorf("answer = %+v", a)
		}
		asked("edit", `{}`, chat.CoversOnce, "")
	})

	t.Run("yes in this chat lasts when Pi is launched again", func(t *testing.T) {
		c := open(t, Options{})
		c.answerAsk("bash", ls, chat.Answer{Confirmed: &yes, Always: true})
		c.send("caete")
		c.turn()
		c.free("bash", ls)
		if len(c.launches()) != 2 {
			t.Errorf("launches = %q", c.launches())
		}
	})

	t.Run("no, with its reason", func(t *testing.T) {
		c := open(t, Options{})
		c.answerAsk("bash", ls, chat.Answer{Confirmed: &no, Always: true, Value: "mejor no"})
		it := c.question(c.lastQuestion())
		if !reflect.DeepEqual(*it.Answer, chat.Answer{Confirmed: &no, Value: "mejor no"}) {
			t.Errorf("answer = %+v", it.Answer)
		}
		c.answerAsk("bash", ls, chat.Answer{}) // a no is not remembered either
		want := []string{`{"allow":false,"reason":"La persona no dio permiso para usar esta herramienta: mejor no"}`, refused}
		if got := c.verdicts(); !reflect.DeepEqual(got, want) {
			t.Errorf("verdicts = %q", got)
		}
	})

	t.Run("a stop with an open permission cancels it", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.ask("bash", ls)
		c.until(ofType(chat.Question))
		id := c.lastQuestion()
		c.stop()
		c.stopped()
		if it := c.question(id); it.Open || it.Answer == nil || !it.Answer.Cancelled {
			t.Errorf("question = %+v", it)
		}
		if got := c.response("p1"); !reflect.DeepEqual(got, fakeEntry{Cancelled: true}) {
			t.Errorf("response = %+v", got)
		}
	})

	t.Run("without asking", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		c.free("bash", ls)
		c.free("write", `{"path":"b"}`)
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed, allowed}) {
			t.Errorf("verdicts = %q", got)
		}
	})

	// put leaves a file in the folder of the conversation.
	put := func(t *testing.T, c *client, name string) {
		t.Helper()
		path := filepath.Join(c.s.opts.Dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("CLAVE=1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	type given struct {
		Allow  bool   `json:"allow"`
		Reason string `json:"reason"`
		Text   string `json:"text"`
	}
	// ended is how the last tool ended.
	ended := func(t *testing.T, c *client) chat.Event {
		t.Helper()
		for _, e := range slices.Backward(c.events) {
			if e.Type == chat.ToolEnded {
				return e
			}
		}
		t.Fatalf("no tool ended: %+v", c.events)
		return chat.Event{}
	}
	// lastVerdict is the last thing the extension got back.
	lastVerdict := func(t *testing.T, c *client) (v given) {
		t.Helper()
		all := c.verdicts()
		if len(all) == 0 || json.Unmarshal([]byte(all[len(all)-1]), &v) != nil {
			t.Fatalf("verdicts = %q", all)
		}
		return v
	}

	for name, noAsk := range map[string]bool{"asking": false, "without asking": true} {
		t.Run("files with keys are blocked, "+name, func(t *testing.T) {
			c := open(t, Options{Mode: unasked(noAsk)})
			put(t, c, ".env")
			for _, call := range [][2]string{
				{"read", `{"path":".env"}`},
				{"read", `{"path":"@.env"}`},
				{"grep", `{"pattern":"x","path":".env"}`},
				{"find", `{"pattern":"*","path":".ssh"}`},
				{"ls", `{"path":".aws"}`},
				{"edit", `{"path":".env"}`},
				{"write", `{"path":"sub/server.pem"}`},
				{"read", `{"path":7}`},
			} {
				// a turn that runs the tool, so it is seen how it ended
				c.send("corre " + call[0] + " " + call[1])
				c.turn()
				if v := lastVerdict(t, c); v.Allow || !strings.Contains(v.Reason, "claves") {
					t.Errorf("%s %s: verdict = %+v", call[0], call[1], v)
				}
				if e := ended(t, c); !e.Blocked {
					t.Errorf("%s %s: ended = %+v", call[0], call[1], e)
				}
			}
			for _, call := range [][2]string{
				{"read", `{"path":"a.go"}`},
				{"read", `{"path":".env.example"}`},
				{"grep", `{"pattern":".env"}`},
				{"ls", `{}`},
			} {
				c.free(call[0], call[1])
				if v := lastVerdict(t, c); !v.Allow {
					t.Errorf("%s %s: verdict = %+v", call[0], call[1], v)
				}
			}
		})

		t.Run("a command that names keys always asks, "+name, func(t *testing.T) {
			c := open(t, Options{Mode: unasked(noAsk)})
			// allowed for the whole chat while it named nothing
			const glob = `{"command":"cat .e*"}`
			if noAsk {
				c.free("bash", glob)
			} else {
				c.answerAsk("bash", glob, chat.Answer{Confirmed: &yes, Always: true})
				c.free("bash", glob)
			}
			put(t, c, ".env")
			for _, call := range [][3]string{
				{"bash", glob, ".env"},
				{"bash", `{"command":"cat .env"}`, ".env"},
				{"bash", `{"command":"cat .env"}`, ".env"},
				{"otra", `{"files":["a",".env"]}`, ".env"},
			} {
				before := c.count(chat.Question)
				c.answerAsk(call[0], call[1], chat.Answer{Confirmed: &yes, Always: true})
				if c.count(chat.Question) != before+1 {
					t.Fatalf("%s %s did not ask", call[0], call[1])
				}
				it := c.question(c.lastQuestion())
				if q := it.Question; q.Covers != chat.CoversOnce || q.Secret != call[2] {
					t.Errorf("%s %s: question = %+v", call[0], call[1], q)
				}
				if it.Answer.Always {
					t.Errorf("%s %s: answer = %+v", call[0], call[1], it.Answer)
				}
			}
		})
	}

	for name, noAsk := range map[string]bool{"asking": false, "without asking": true} {
		t.Run("a command that deletes or overwrites always asks, "+name, func(t *testing.T) {
			c := open(t, Options{Mode: unasked(noAsk)})
			// allowed for the whole chat while it overwrote nothing
			const write = `{"command":"echo x > a.txt"}`
			if noAsk {
				c.free("bash", write)
			} else {
				c.answerAsk("bash", write, chat.Answer{Confirmed: &yes, Always: true})
				c.free("bash", write)
			}
			put(t, c, "a.txt")
			for _, call := range []struct {
				input string
				harm  chat.Harm
			}{
				{write, chat.HarmOverwrite},
				{`{"command":"rm -rf dist"}`, chat.HarmDelete},
				{`{"command":"rm -rf dist"}`, chat.HarmDelete},
				{`{"command":"git reset --hard"}`, chat.HarmDiscard},
			} {
				before := c.count(chat.Question)
				c.answerAsk("bash", call.input, chat.Answer{Confirmed: &yes, Always: true})
				if c.count(chat.Question) != before+1 {
					t.Fatalf("%s did not ask", call.input)
				}
				it := c.question(c.lastQuestion())
				if q := it.Question; q.Covers != chat.CoversOnce || q.Harm != call.harm {
					t.Errorf("%s: question = %+v", call.input, q)
				}
				if it.Answer.Always {
					t.Errorf("%s: answer = %+v", call.input, it.Answer)
				}
			}
		})
	}

	t.Run("a blocked tool ends blocked", func(t *testing.T) {
		c := open(t, Options{})
		c.send(`corre read {"path":".env"}`)
		c.turn()
		if e := ended(t, c); !e.Blocked || !e.Failed || !strings.Contains(e.Text, "claves") {
			t.Errorf("ended = %+v", e)
		}
		// one the person said no to was not blocked
		c.send(`corre bash {"command":"ls"}`)
		c.until(ofType(chat.Question))
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &no})
		c.turn()
		if e := ended(t, c); e.Blocked {
			t.Errorf("ended = %+v", e)
		}
	})

	for name, noAsk := range map[string]bool{"asking": false, "without asking": true} {
		t.Run("a write counts its lines, "+name, func(t *testing.T) {
			c := open(t, Options{Mode: unasked(noAsk)})
			write := func(file, content string) *chat.Lines {
				t.Helper()
				input, _ := json.Marshal(map[string]string{"path": file, "content": content})
				c.send("corre write " + string(input))
				if !noAsk {
					c.until(ofType(chat.Question))
					c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
				}
				c.turn()
				for _, e := range slices.Backward(c.events) {
					if e.Type == chat.ToolEnded {
						return e.Lines
					}
				}
				t.Fatalf("no tool ended: %+v", c.events)
				return nil
			}
			put := func(file, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(c.s.opts.Dir, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want := func(got *chat.Lines, added, removed int) {
				t.Helper()
				if got == nil || *got != (chat.Lines{Added: added, Removed: removed}) {
					t.Errorf("lines = %+v, want +%d -%d", got, added, removed)
				}
			}
			want(write("nuevo", "a\nb\n"), 2, 0)
			put("viejo", "a\nb\n")
			want(write("viejo", "a\nc\nd\n"), 2, 1)
			put("binario", "a\x00b")
			put("enorme", strings.Repeat("a\n", 1<<20))
			for _, file := range []string{"binario", "enorme"} {
				if got := write(file, "a\n"); got != nil {
					t.Errorf("%s: lines = %+v", file, got)
				}
			}
		})
	}

	t.Run("a tool that fails while stopping ends cancelled", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.send("no termina")
		c.until(ofType(chat.ToolStarted))
		c.stop()
		c.stopped()
		i := slices.IndexFunc(c.chat.Items, func(it chat.Item) bool { return it.Kind == chat.KindTool })
		if it := c.chat.Items[i]; !it.Cancelled || it.Failed || it.Text != "cortada" {
			t.Errorf("tool = %+v", it)
		}
	})

	t.Run("the output of grep hides the files with keys", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		put(t, c, ".env")
		put(t, c, "sub/.env.local")
		c.send("salida a.go:1: visible\n.env:1: ZAFIRO\n.env-2- RUBI\nsub/.env.local:3: OPALO\n.env.example:1: plantilla\n\n[1 matches limit reached]")
		c.turn()
		got := lastVerdict(t, c)
		for _, want := range []string{"a.go:1: visible", ".env.example:1: plantilla", "[1 matches limit reached]", "ocultó", ".env, sub/.env.local"} {
			if !strings.Contains(got.Text, want) {
				t.Errorf("no %q in %q", want, got.Text)
			}
		}
		for _, hidden := range []string{"ZAFIRO", "RUBI", "OPALO"} {
			if strings.Contains(got.Text, hidden) {
				t.Errorf("%q shows: %q", hidden, got.Text)
			}
		}
		if c.count(chat.Question) != 0 {
			t.Errorf("a question for the output of grep: %+v", c.events)
		}
	})

	// nothingSent fails if Pi was given a message.
	nothingSent := func(t *testing.T, c *client, prompts int) {
		t.Helper()
		if n := c.commands("prompt"); n != prompts {
			t.Errorf("prompts = %d, want %d: %+v", n, prompts, c.received())
		}
	}

	for _, mode := range []string{"ausente", "rota"} {
		t.Run("without the extension nothing is sent: "+mode, func(t *testing.T) {
			broken := filepath.Join(t.TempDir(), "roto")
			if err := os.WriteFile(broken, []byte(mode), 0o600); err != nil {
				t.Fatal(err)
			}
			c := open(t, Options{Env: []string{fakeExtensionVar + "=" + broken}})
			if err := c.s.Ready(); !errors.Is(err, ErrNoPermissions) {
				t.Fatalf("Ready = %v", err)
			}
			if err := c.s.Send("hola"); !errors.Is(err, ErrNoPermissions) {
				t.Fatalf("Send = %v", err)
			}
			nothingSent(t, c, 0)
		})

		t.Run("nor after launching Pi again: "+mode, func(t *testing.T) {
			broken := filepath.Join(t.TempDir(), "roto")
			c := open(t, Options{Env: []string{fakeExtensionVar + "=" + broken}})
			c.send("caete")
			c.turn()
			if err := os.WriteFile(broken, []byte(mode), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := c.s.Send("hola"); !errors.Is(err, ErrNoPermissions) {
				t.Fatalf("Send = %v", err)
			}
			nothingSent(t, c, 1)
		})
	}
}
