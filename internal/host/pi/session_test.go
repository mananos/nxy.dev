package pi

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	testWait = 20 * time.Second
	// askPause is how long the fake takes to answer after asking a question.
	askPause = 600 * time.Millisecond
)

func pause() { time.Sleep(askPause) }

// blocked is a reader that never returns.
type blocked struct{}

func (blocked) Read([]byte) (int, error) {
	time.Sleep(time.Hour)
	return 0, errors.New("nunca")
}

// es is the language the tests ask for.
var es = words.New("es")

// client drives a Session over the fake Pi the way a screen would.
type client struct {
	t      *testing.T
	s      *Session
	log    string
	chat   chat.Chat
	events []chat.Event
}

func open(t *testing.T, o Options) *client {
	t.Helper()
	log := filepath.Join(t.TempDir(), "fake.jsonl")
	o.Dir = t.TempDir()
	if o.Words == nil {
		o.Words = es
	}
	o.Env = append(o.Env, fakeVar+"=1", fakeLogVar+"="+log)
	o.argv = []string{os.Args[0]}
	s, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return &client{t: t, s: s, log: log}
}

func (c *client) send(text string) {
	c.t.Helper()
	if err := c.s.Send(text); err != nil {
		c.t.Fatalf("Send(%q): %v", text, err)
	}
}

// until applies events up to the first that matches.
func (c *client) until(match func(chat.Event) bool) {
	c.t.Helper()
	timeout := time.After(testWait)
	for {
		select {
		case e, ok := <-c.s.Events():
			if !ok {
				c.t.Fatalf("events closed: %+v", c.events)
			}
			c.events = append(c.events, e)
			c.chat.Apply(e)
			if match(e) {
				return
			}
		case <-timeout:
			c.t.Fatalf("no event: %+v", c.events)
		}
	}
}

func ofType(types chat.Type) func(chat.Event) bool {
	return func(e chat.Event) bool { return e.Type == types }
}

func (c *client) count(types chat.Type) int {
	n := 0
	for _, e := range c.events {
		if e.Type == types {
			n++
		}
	}
	return n
}

// received is what the fake logged.
func (c *client) received() []fakeEntry {
	c.t.Helper()
	f, err := os.Open(c.log)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []fakeEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxWhole)
	for sc.Scan() {
		var e fakeEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func (c *client) launches() [][]string {
	var out [][]string
	for _, e := range c.received() {
		if e.Argv != nil {
			argv := slices.Clone(e.Argv)
			// the extension of permissions goes in every launch: see TestPermissions
			if i := slices.Index(argv, "--extension"); i >= 0 {
				argv = slices.Delete(argv, i, i+2)
			}
			out = append(out, argv)
		}
	}
	return out
}

func (c *client) wantTurn(result chat.Result, items ...string) {
	c.t.Helper()
	if c.chat.Turn.Running || c.chat.Turn.Result != result {
		c.t.Errorf("turn = %+v, want %s", c.chat.Turn, result)
	}
	if got := texts(c.chat); !reflect.DeepEqual(got, items) {
		c.t.Errorf("items = %q, want %q", got, items)
	}
}

func TestSession(t *testing.T) {
	t.Run("a message and its answer live", func(t *testing.T) {
		c := open(t, Options{})
		c.send("decí hola")
		c.until(ofType(chat.TurnEnded))
		c.wantTurn(chat.Done, "decí hola", "hola")
		var deltas []string
		for _, e := range c.events {
			if e.Delta != "" {
				deltas = append(deltas, e.Delta)
			}
		}
		if !reflect.DeepEqual(deltas, []string{"ho", "la"}) {
			t.Errorf("deltas = %q", deltas)
		}
		if c.count(chat.TurnStarted) != 1 || c.chat.Model != "anthropic/opus" || c.chat.Effort != "high" {
			t.Errorf("events = %+v", c.events)
		}
		if got := c.launches(); !reflect.DeepEqual(got, [][]string{{"--mode", "rpc"}}) {
			t.Errorf("launches = %q", got)
		}
		for _, e := range c.received() {
			if e.Type == "prompt" && e.StreamingMode != "steer" {
				t.Errorf("prompt = %+v", e)
			}
		}
	})

	t.Run("model, effort and session are passed to Pi", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "vieja.jsonl")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		c := open(t, Options{Model: "anthropic/sonnet", Effort: "low", Session: file})
		c.send("hola")
		want := [][]string{{"--mode", "rpc", "--session", file}}
		if got := c.launches(); !reflect.DeepEqual(got, want) {
			t.Errorf("launches = %q", got)
		}
		if got := c.sent(); !slices.Contains(got, "set_model anthropic/sonnet") || !slices.Contains(got, "set_thinking_level low") {
			t.Errorf("commands = %q", got)
		}
	})

	t.Run("the session file is reported live, and once", func(t *testing.T) {
		c := open(t, Options{})
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if c.chat.Session != "/sesiones/uno.jsonl" || c.count(chat.Session) != 1 {
			t.Errorf("events = %+v", c.events)
		}
		c.send("caete")
		c.until(ofType(chat.TurnEnded))
		c.send("seguimos") // launches again, with the same file
		c.until(ofType(chat.TurnEnded))
		if len(c.launches()) != 2 || c.count(chat.Session) != 1 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("a session file that is gone launches nothing", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "borrada.jsonl")
		log := filepath.Join(t.TempDir(), "fake.jsonl")
		s, err := Open(Options{
			Dir:     t.TempDir(),
			Session: file,
			Env:     []string{fakeVar + "=1", fakeLogVar + "=" + log},
			argv:    []string{os.Args[0]},
		})
		if s != nil {
			_ = s.Close()
		}
		if !errors.Is(err, ErrNoSession) || !strings.Contains(es.Error(err), file) {
			t.Fatalf("err = %v", err)
		}
		if got := (&client{t: t, log: log}).launches(); got != nil {
			t.Errorf("launches = %q", got)
		}
	})

	t.Run("a tool", func(t *testing.T) {
		c := open(t, Options{})
		c.send("herramienta")
		c.until(ofType(chat.TurnEnded))
		c.wantTurn(chat.Done, "herramienta", "a.go\nb.go\n")
		if it := c.chat.Items[1]; it.Kind != chat.KindTool || it.Tool != "bash" || it.Open {
			t.Errorf("tool = %+v", it)
		}
	})

	t.Run("a message during a turn is queued", func(t *testing.T) {
		c := open(t, Options{})
		c.send("largo")
		c.until(func(e chat.Event) bool { return e.Delta != "" })
		if !c.chat.Turn.Running {
			t.Fatalf("turn = %+v", c.chat.Turn)
		}
		c.send("y además")
		c.until(func(e chat.Event) bool { return e.Type == chat.Queue })
		if !reflect.DeepEqual(c.chat.Queue.Steering, []string{"y además"}) {
			t.Errorf("queue = %+v", c.chat.Queue)
		}
		c.until(ofType(chat.TurnEnded))
		c.wantTurn(chat.Done, "largo", "trabajando", "y además", "visto")
		if c.count(chat.TurnStarted) != 1 || c.count(chat.TurnEnded) != 1 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("while compacting it steers", func(t *testing.T) {
		c := open(t, Options{})
		c.send("compactando")
		c.until(ofType(chat.Compacting))
		c.send("mientras")
		c.until(ofType(chat.TurnEnded))
		var sent []string
		for _, e := range c.received() {
			if e.Message != "" {
				sent = append(sent, e.Type)
			}
		}
		if !reflect.DeepEqual(sent, []string{"prompt", "steer"}) {
			t.Errorf("commands = %q", sent)
		}
	})

	t.Run("handled opens no turn", func(t *testing.T) {
		c := open(t, Options{})
		c.send("/comando")
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if c.count(chat.TurnStarted) != 1 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("a rejected prompt is an error", func(t *testing.T) {
		c := open(t, Options{})
		err := c.s.Send("rechazado")
		if err == nil || !strings.Contains(es.Error(err), "no hay modelo") {
			t.Fatalf("err = %v", err)
		}
		var p *chat.Problem
		if !errors.As(err, &p) || p.Trouble != chat.TroubleOther {
			t.Fatalf("problem = %#v", err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if !slices.ContainsFunc(c.events, func(e chat.Event) bool { return e.Type == chat.Notice && e.Trouble == chat.TroubleOther }) {
			t.Errorf("the rejection is not an event: %+v", c.events)
		}
		if c.count(chat.TurnStarted) != 1 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("a crash fails the turn and the next message relaunches", func(t *testing.T) {
		c := open(t, Options{})
		c.send("caete")
		c.until(ofType(chat.TurnEnded))
		if c.chat.Turn.Result != chat.Failed || c.chat.Turn.Trouble != chat.TroubleCut || !strings.Contains(c.chat.Turn.Error, "se rompió todo") {
			t.Fatalf("turn = %+v", c.chat.Turn)
		}
		c.send("seguimos")
		c.until(ofType(chat.TurnEnded))
		c.wantTurn(chat.Done, "caete", "a medias", "seguimos", "hola")
		want := [][]string{
			{"--mode", "rpc"},
			{"--mode", "rpc", "--session", "/sesiones/uno.jsonl"},
		}
		if got := c.launches(); !reflect.DeepEqual(got, want) {
			t.Errorf("launches = %q", got)
		}
	})

	t.Run("a crash without a turn is the error of the message", func(t *testing.T) {
		c := open(t, Options{})
		err := c.s.Send("morite")
		if err == nil || !strings.Contains(es.Error(err), "sin credenciales") {
			t.Fatalf("err = %v", err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if c.count(chat.TurnEnded) != 1 || c.chat.Turn.Result != chat.Done || len(c.launches()) != 2 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("a consumer that does not read holds nothing back", func(t *testing.T) {
		c := open(t, Options{})
		c.send("muchos")
		for end := time.Now().Add(testWait); ; time.Sleep(10 * time.Millisecond) {
			if slices.ContainsFunc(c.received(), func(e fakeEntry) bool { return e.Type == "wrote_all" }) {
				break
			}
			if time.Now().After(end) {
				t.Fatal("Pi was left blocked writing")
			}
		}
		c.send("/comando")
		c.until(ofType(chat.TurnEnded))
		c.wantTurn(chat.Done, strings.Repeat("x", 5000))
	})

	t.Run("no response in time", func(t *testing.T) {
		c := open(t, Options{timeout: 200 * time.Millisecond})
		if err := c.s.Send("mudo"); !errors.Is(err, ErrNoReply) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a compaction pauses the deadline", func(t *testing.T) {
		c := open(t, Options{timeout: time.Second})
		c.send("compacta antes")
		c.until(ofType(chat.TurnEnded))
	})

	t.Run("an open question pauses the deadline", func(t *testing.T) {
		c := open(t, Options{timeout: askPause / 3})
		c.send("pregunta")
	})

	t.Run("a Pi that does not read blocks nobody", func(t *testing.T) {
		c := open(t, Options{timeout: time.Second})
		c.send("sordo")
		if err := c.s.Send(strings.Repeat("x", 4<<20)); !errors.Is(err, ErrNoReply) {
			t.Fatalf("err = %v", err)
		}
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Close", func(t *testing.T) {
		c := open(t, Options{})
		c.send("largo")
		closed := make(chan error)
		go func() { closed <- c.s.Close() }()
		c.until(ofType(chat.TurnEnded))
		if c.chat.Turn.Result != chat.Stopped {
			t.Errorf("turn = %+v", c.chat.Turn)
		}
		select {
		case err := <-closed:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(testWait):
			t.Fatal("Close did not return")
		}
		select {
		case e, ok := <-c.s.Events():
			if ok {
				t.Errorf("event after the end: %+v", e)
			}
		case <-time.After(testWait):
			t.Fatal("events were not closed")
		}
		if err := c.s.Send("tarde"); !errors.Is(err, ErrClosed) {
			t.Errorf("err = %v", err)
		}
		if err := c.s.Close(); err != nil {
			t.Errorf("second Close: %v", err)
		}
	})
}

func TestSendLater(t *testing.T) {
	// what Pi got of the messages: the command and how it was to be taken
	got := func(c *client) (out []string) {
		for _, e := range c.received() {
			if e.Message != "" {
				out = append(out, e.Type+" "+e.StreamingMode+" "+e.Message)
			}
		}
		return out
	}
	later := func(c *client, text string) {
		c.t.Helper()
		if err := c.s.SendLater(text); err != nil {
			c.t.Fatal(err)
		}
	}

	t.Run("during a turn it follows up", func(t *testing.T) {
		c := open(t, Options{})
		c.send("largo")
		c.until(func(e chat.Event) bool { return e.Delta != "" })
		later(c, "y después")
		c.until(func(e chat.Event) bool { return e.Type == chat.Queue })
		if !reflect.DeepEqual(c.chat.Queue.FollowUp, []string{"y después"}) || len(c.chat.Queue.Steering) != 0 {
			t.Errorf("queue = %+v", c.chat.Queue)
		}
		c.until(ofType(chat.TurnEnded))
		want := []string{"prompt steer largo", "prompt followUp y después"}
		if sent := got(c); !reflect.DeepEqual(sent, want) {
			t.Errorf("commands = %q", sent)
		}
	})

	t.Run("at rest it is a prompt", func(t *testing.T) {
		c := open(t, Options{})
		later(c, "hola")
		c.until(ofType(chat.TurnEnded))
		if sent := got(c); !reflect.DeepEqual(sent, []string{"prompt followUp hola"}) {
			t.Errorf("commands = %q", sent)
		}
	})

	t.Run("while compacting it is a follow_up", func(t *testing.T) {
		c := open(t, Options{})
		c.send("compactando")
		c.until(ofType(chat.Compacting))
		later(c, "mientras")
		c.until(ofType(chat.TurnEnded))
		want := []string{"prompt steer compactando", "follow_up  mientras"}
		if sent := got(c); !reflect.DeepEqual(sent, want) {
			t.Errorf("commands = %q", sent)
		}
	})
}
