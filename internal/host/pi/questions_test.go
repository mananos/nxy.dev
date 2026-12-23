package pi

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func (c *client) answer(id string, a chat.Answer) {
	c.t.Helper()
	if err := c.s.Answer(id, a); err != nil {
		c.t.Fatalf("Answer(%q): %v", id, err)
	}
}

// question returns the item of the question with that id.
func (c *client) question(id string) chat.Item {
	c.t.Helper()
	i := slices.IndexFunc(c.chat.Items, func(it chat.Item) bool { return it.Kind == chat.KindQuestion && it.ID == id })
	if i < 0 {
		c.t.Fatalf("no question %q: %+v", id, c.chat.Items)
	}
	return c.chat.Items[i]
}

// response waits for the fake to receive the answer to a question.
func (c *client) response(id string) fakeEntry {
	c.t.Helper()
	got := c.logged(func(e fakeEntry) bool { return e.Type == "extension_ui_response" && e.ID == id })
	got.Type, got.ID = "", ""
	return got
}

func asked(id string) func(chat.Event) bool {
	return func(e chat.Event) bool { return e.Type == chat.Question && e.ID == id }
}

func TestQuestions(t *testing.T) {
	value := func(s string) *string { return &s }
	yes, no := true, false

	t.Run("the four of them go and come back", func(t *testing.T) {
		c := open(t, Options{})
		c.send("cuatro")
		c.until(asked("e1"))
		for id, want := range map[string]chat.Ask{
			"s1": {Kind: chat.AskSelect, Title: "¿Cuál?", Options: []string{"a", "b"}, TimeoutMS: 60000},
			"c1": {Kind: chat.AskConfirm, Title: "¿Seguro?", Message: "se borra"},
			"i1": {Kind: chat.AskInput, Title: "Nombre", Placeholder: "uno"},
			"e1": {Kind: chat.AskEditor, Title: "Texto", Prefill: "antes\ndespués"},
		} {
			it := c.question(id)
			if !it.Open || !reflect.DeepEqual(*it.Question, want) {
				t.Errorf("%s = %+v, open %v", id, *it.Question, it.Open)
			}
		}
		answers := []struct {
			id       string
			give     chat.Answer
			response fakeEntry
		}{
			{"s1", chat.Answer{Value: "b"}, fakeEntry{Value: value("b")}},
			{"c1", chat.Answer{Confirmed: &no}, fakeEntry{Confirmed: &no}},
			{"i1", chat.Answer{Value: ""}, fakeEntry{Value: value("")}},
			{"e1", chat.Answer{Value: "nuevo"}, fakeEntry{Value: value("nuevo")}},
		}
		for _, a := range answers {
			c.answer(a.id, a.give)
			if got := c.response(a.id); !reflect.DeepEqual(got, a.response) {
				t.Errorf("%s: response = %+v", a.id, got)
			}
		}
		c.until(ofType(chat.TurnEnded))
		for _, a := range answers {
			if it := c.question(a.id); it.Open || it.Cancelled || it.Answer == nil || !reflect.DeepEqual(*it.Answer, a.give) {
				t.Errorf("%s = %+v", a.id, it)
			}
		}
		if c.count(chat.Answered) != 4 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("confirming and cancelling", func(t *testing.T) {
		c := open(t, Options{})
		c.send("cuatro")
		c.until(asked("e1"))
		c.answer("c1", chat.Answer{Confirmed: &yes})
		if got := c.response("c1"); !reflect.DeepEqual(got, fakeEntry{Confirmed: &yes}) {
			t.Errorf("response = %+v", got)
		}
		for _, id := range []string{"s1", "i1", "e1"} {
			c.answer(id, chat.Answer{Value: "se ignora", Cancelled: true})
			if got := c.response(id); !reflect.DeepEqual(got, fakeEntry{Cancelled: true}) {
				t.Errorf("%s: response = %+v", id, got)
			}
		}
		c.until(ofType(chat.TurnEnded))
		if it := c.question("s1"); it.Open || *it.Answer != (chat.Answer{Cancelled: true}) {
			t.Errorf("s1 = %+v", it)
		}
	})

	t.Run("an unknown or answered id is an error", func(t *testing.T) {
		c := open(t, Options{})
		if err := c.s.Answer("nada", chat.Answer{}); !errors.Is(err, ErrNoQuestion) {
			t.Errorf("unknown: %v", err)
		}
		c.send("cuatro")
		c.until(asked("e1"))
		c.answer("s1", chat.Answer{Value: "a"})
		if err := c.s.Answer("s1", chat.Answer{Value: "b"}); !errors.Is(err, ErrNoQuestion) {
			t.Errorf("twice: %v", err)
		}
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Answer("c1", chat.Answer{}); !errors.Is(err, ErrClosed) {
			t.Errorf("closed: %v", err)
		}
	})

	t.Run("a question that times out is cancelled", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.send("vence")
		c.until(ofType(chat.Answered))
		if it := c.question("t1"); it.Open || *it.Answer != (chat.Answer{Cancelled: true}) {
			t.Errorf("t1 = %+v", it)
		}
		if err := c.s.Answer("t1", chat.Answer{Value: "tarde"}); !errors.Is(err, ErrNoQuestion) {
			t.Errorf("late: %v", err)
		}
		c.stop()
		if n := c.commands("extension_ui_response"); n != 0 {
			t.Errorf("responses = %d", n)
		}
	})

	t.Run("out of a turn, and notify", func(t *testing.T) {
		c := open(t, Options{})
		c.send("/preguntar")
		c.until(asked("f1"))
		c.answer("f1", chat.Answer{Value: "a"})
		c.response("f1")
		c.send("avisos")
		c.until(ofType(chat.TurnEnded))
		var notices []string
		for _, it := range c.chat.Items {
			if it.Kind == chat.KindNotice {
				notices = append(notices, it.Level+": "+it.Text)
			}
		}
		if !reflect.DeepEqual(notices, []string{"error: falló", "info: listo"}) {
			t.Errorf("notices = %q", notices)
		}
		if c.count(chat.Question) != 1 {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("a stop cancels the open question before the abort", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.send("espera respuesta")
		c.until(asked("w1"))
		c.stop()
		c.stopped()
		if it := c.question("w1"); it.Open || it.Answer == nil || !it.Answer.Cancelled {
			t.Errorf("w1 = %+v", it)
		}
		var sent []string
		for _, e := range c.received() {
			if e.Type != "" && e.Type != "get_commands" && e.Type != "get_state" && e.Type != "prompt" && e.Type != "get_session_stats" {
				sent = append(sent, e.Type)
			}
		}
		if !reflect.DeepEqual(sent, []string{"extension_ui_response", "clear_queue", "abort"}) {
			t.Errorf("commands = %q", sent)
		}
		if err := c.s.Answer("w1", chat.Answer{}); !errors.Is(err, ErrNoQuestion) {
			t.Errorf("after the stop: %v", err)
		}
	})

	t.Run("a stop with a question and no turn cancels it", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.send("/preguntar")
		c.until(asked("f1"))
		c.stop()
		if got := c.response("f1"); !reflect.DeepEqual(got, fakeEntry{Cancelled: true}) {
			t.Errorf("response = %+v", got)
		}
		c.until(ofType(chat.Answered))
		if c.commands("abort") != 0 {
			t.Errorf("commands = %+v", c.received())
		}
	})
}
