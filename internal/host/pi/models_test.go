package pi

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// sent is the commands the fake received that choose or ask about the model.
func (c *client) sent() []string {
	var out []string
	for _, e := range c.received() {
		switch e.Type {
		case "get_available_models", "get_state", "prompt":
			out = append(out, e.Type)
		case "set_model":
			out = append(out, e.Type+" "+e.Provider+"/"+e.ModelID)
		case "set_thinking_level":
			out = append(out, e.Type+" "+e.Level)
		}
	}
	return out
}

// contextAfter sends a message and returns the context reported after it.
func (c *client) contextAfter(text string) chat.ContextUse {
	c.t.Helper()
	c.send(text)
	c.until(ofType(chat.Context))
	if c.chat.Turn.Running || c.chat.Context == nil {
		c.t.Fatalf("context = %+v, turn = %+v", c.chat.Context, c.chat.Turn)
	}
	return *c.chat.Context
}

func number(n int) *int { return &n }

func TestModels(t *testing.T) {
	mute := []string{fakeModeVar + "=mudo"}

	t.Run("the configured ones", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Models()
		if err != nil {
			t.Fatal(err)
		}
		want := []chat.ModelInfo{
			{Provider: "anthropic", ID: "opus", Name: "Opus", Window: number(200000)},
			{Provider: "anthropic", ID: "sonnet", Name: "Sonnet", Window: number(200000)},
			{Provider: "otro", ID: "casa/chico", Name: "Chico"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("models = %+v", got)
		}
	})

	t.Run("the levels of each one, by the rule of Pi", func(t *testing.T) {
		for described, want := range map[string][]string{
			`{}`:                  nil, // not told
			`{"reasoning":false}`: {"off"},
			`{"reasoning":true}`:  {"off", "minimal", "low", "medium", "high"},
			`{"reasoning":true,"thinkingLevelMap":{"minimal":null,"xhigh":"x","max":null}}`: {"off", "low", "medium", "high", "xhigh"},
			`{"reasoning":true,"thinkingLevelMap":{"off":null,"max":"max"}}`:                {"minimal", "low", "medium", "high", "max"},
		} {
			var m piModel
			if err := json.Unmarshal([]byte(described), &m); err != nil {
				t.Fatal(err)
			}
			if got := m.levels(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %q, want %q", described, got, want)
			}
		}
	})

	t.Run("the model and the effort are set before the state is asked", func(t *testing.T) {
		c := open(t, Options{Model: "anthropic/sonnet", Effort: "low"})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		want := []string{"get_available_models", "set_model anthropic/sonnet", "set_thinking_level low", "get_state", "prompt"}
		if got := c.sent(); !reflect.DeepEqual(got, want) {
			t.Errorf("commands = %q", got)
		}
		if c.chat.Model != "anthropic/sonnet" || c.chat.Effort != "low" || c.count(chat.Effort) != 1 {
			t.Errorf("events = %+v", c.events)
		}
		if got := c.launches(); !reflect.DeepEqual(got, [][]string{{"--mode", "rpc"}}) {
			t.Errorf("launches = %q", got)
		}
	})

	t.Run("changing in the middle of a turn", func(t *testing.T) {
		c := open(t, Options{})
		c.send("largo")
		if err := c.s.SetModel("otro", "casa/chico"); err != nil {
			t.Fatal(err)
		}
		c.until(func(e chat.Event) bool { return e.Type == chat.Model && e.Model == "otro/casa/chico" })
		if !c.chat.Turn.Running {
			t.Errorf("turn = %+v", c.chat.Turn)
		}
		if got, err := c.s.Efforts(); err != nil || !reflect.DeepEqual(got, []string{"off"}) {
			t.Errorf("efforts = %q, %v", got, err)
		}
		c.send("seguí")
		c.until(ofType(chat.TurnEnded))
	})

	t.Run("each model has its levels", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Efforts()
		if err != nil || !reflect.DeepEqual(got, []string{"off", "low", "high"}) {
			t.Fatalf("efforts = %q, %v", got, err)
		}
		if err := c.s.SetEffort("low"); err != nil {
			t.Fatal(err)
		}
		c.until(func(e chat.Event) bool { return e.Type == chat.Effort && e.Effort == "low" })
	})

	t.Run("a model Pi does not have gets no message", func(t *testing.T) {
		c := open(t, Options{Model: "lejos/nada", Effort: "low"})
		err := c.s.Ready()
		if !errors.Is(err, ErrNoModel) || !strings.Contains(es.Error(err), "lejos/nada") || !strings.HasSuffix(es.Error(err), ".\nElegí otro con /model.") {
			t.Fatalf("Ready = %v", err)
		}
		for _, text := range []string{"hola", "caete"} {
			if err := c.s.Send(text); !errors.Is(err, ErrNoModel) {
				t.Fatalf("Send = %v", err)
			}
		}
		if got := c.sent(); !reflect.DeepEqual(got, []string{"get_available_models", "get_state"}) {
			t.Errorf("commands = %q", got)
		}
		if err := c.s.SetModel("anthropic", "nada"); err == nil {
			t.Error("a model that is not there was set")
		}
		if err := c.s.SetModel("anthropic", "sonnet"); err != nil {
			t.Fatal(err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if c.chat.Model != "anthropic/sonnet" || c.count(chat.Model) != 1 || c.count(chat.Notice) != 2 { // the missing one and the refused change
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("the effort asked for survives choosing another model", func(t *testing.T) {
		c := open(t, Options{Model: "lejos/nada", Effort: "low"})
		if err := c.s.Ready(); !errors.Is(err, ErrNoModel) {
			t.Fatalf("Ready = %v", err)
		}
		if err := c.s.SetModel("anthropic", "sonnet"); err != nil { // it brings "off"
			t.Fatal(err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if c.chat.Effort != "low" {
			t.Errorf("effort = %q: %+v", c.chat.Effort, c.events)
		}
		for _, e := range c.events {
			if e.Type == chat.Effort && e.Effort != "low" {
				t.Errorf("the level of the model was told: %+v", e)
			}
		}
		// and on the process that follows
		c.send("caete")
		c.until(ofType(chat.TurnEnded))
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		var levels []string
		for _, command := range c.sent() {
			if level, ok := strings.CutPrefix(command, "set_thinking_level "); ok {
				levels = append(levels, level)
			}
		}
		if !reflect.DeepEqual(levels, []string{"low", "low"}) || c.chat.Effort != "low" {
			t.Errorf("levels = %q, effort = %q", levels, c.chat.Effort)
		}
	})

	t.Run("stopping while it prepares lets the message go", func(t *testing.T) {
		c := open(t, Options{Env: mute})
		sent := make(chan error, 1)
		go func() { sent <- c.s.Send("hola") }()
		for end := time.Now().Add(testWait); ; time.Sleep(10 * time.Millisecond) {
			c.stop()
			select {
			case err := <-sent:
				if !errors.Is(err, ErrStopped) {
					t.Fatalf("Send = %v", err)
				}
				if c.commands("prompt")+c.commands("abort") != 0 {
					t.Errorf("commands = %+v", c.received())
				}
				return
			default:
			}
			if time.Now().After(end) {
				t.Fatal("the message was not let go")
			}
		}
	})

	t.Run("closing while it prepares lets go who waits", func(t *testing.T) {
		c := open(t, Options{Env: mute})
		got := make(chan error, 2)
		go func() { got <- c.s.Send("hola") }()
		go func() { got <- c.s.Ready() }()
		c.logged(func(e fakeEntry) bool { return e.Type == "get_state" })
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := <-got; !errors.Is(err, ErrClosed) {
				t.Errorf("err = %v", err)
			}
		}
	})

	t.Run("a Pi that does not get ready", func(t *testing.T) {
		c := open(t, Options{Env: mute, prepare: 500 * time.Millisecond})
		if err := c.s.Send("hola"); !errors.Is(err, ErrNoReply) {
			t.Fatalf("Send = %v", err)
		}
		if err := c.s.Ready(); !errors.Is(err, ErrNoReply) {
			t.Fatalf("Ready = %v", err)
		}
	})

	t.Run("the context after each answer, known or not", func(t *testing.T) {
		c := open(t, Options{})
		for _, tc := range []struct {
			text string
			want chat.ContextUse
		}{
			{"hola", chat.ContextUse{Used: number(1234), Window: number(200000)}},
			{"sin dato", chat.ContextUse{Window: number(200000)}},
			{"sin ventana", chat.ContextUse{}},
		} {
			if got := c.contextAfter(tc.text); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s: context = %+v", tc.text, got)
			}
		}
	})

	t.Run("the context after a compaction", func(t *testing.T) {
		c := open(t, Options{})
		c.send("compacta antes")
		c.until(ofType(chat.Compacted))
		c.until(ofType(chat.Context))
	})
}
