package pi

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed, allowed, `{"allow":false}`, allowed, allowed}) {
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
		want := []string{`{"allow":false,"reason":"mejor no"}`, `{"allow":false}`}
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
		c := open(t, Options{NoAsk: true})
		c.free("bash", ls)
		c.free("write", `{"path":"b"}`)
		if got := c.verdicts(); !reflect.DeepEqual(got, []string{allowed, allowed}) {
			t.Errorf("verdicts = %q", got)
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
