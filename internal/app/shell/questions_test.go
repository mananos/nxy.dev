package shell

import (
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestQuestions(t *testing.T) {
	said := words.New("es")
	now := time.Now()
	item := func(id string, ask chat.Ask) chat.Item {
		return chat.Item{Kind: chat.KindQuestion, ID: id, Open: true, Question: &ask}
	}
	conversation := chat.Chat{Items: []chat.Item{
		item("si", chat.Ask{Kind: chat.AskConfirm}),
		item("texto", chat.Ask{Kind: chat.AskInput, Prefill: "antes"}),
		item("lista", chat.Ask{Kind: chat.AskSelect, Options: []string{"uno", "dos"}}),
	}}
	enter, tab, up, down := input.Key{Kind: input.Enter}, input.Key{Kind: input.Tab}, input.Key{Kind: input.Up}, input.Key{Kind: input.Down}
	rune_ := func(text string) input.Key { return input.Key{Kind: input.Rune, Text: text} }
	// asked has the first question current, and gives the open ones
	asked := func(t *testing.T) (*questions, []chat.Item) {
		t.Helper()
		q := &questions{}
		open := q.openIn(conversation, false)
		if len(open) != 3 || !q.next(said, open, now) || q.id() != "si" {
			t.Fatalf("first: %d open, %q current", len(open), q.id())
		}
		return q, open
	}
	press := func(q *questions, open []chat.Item, keys ...input.Key) (got pressed) {
		for _, k := range keys {
			got = q.key(said, k, 0, open)
		}
		return got
	}

	t.Run("one at a time", func(t *testing.T) {
		q, open := asked(t)
		if q.next(said, open, now) || q.id() != "si" {
			t.Fatal("the current one stays while it is open")
		}
		if v := q.view(open); v.ID != "si" || v.Number != 1 || v.Total != 3 || v.Selected != 2 {
			t.Fatalf("view: %+v", v)
		}
		got := press(q, open, up, enter)
		if got.answer == nil || got.answer.Confirmed == nil || !*got.answer.Confirmed || got.passed {
			t.Fatalf("yes: %+v", got)
		}
		if id := q.replied(); id != "si" {
			t.Fatalf("replied: %q", id)
		}
		open = q.openIn(conversation, false)
		if len(open) != 2 || !q.next(said, open, now) || q.id() != "texto" {
			t.Fatalf("second: %d open, %q current", len(open), q.id())
		}
		if len(q.openIn(conversation, true)) != 0 {
			t.Fatal("none is open while stopping")
		}
		if q.next(said, nil, now) || q.id() != "" || q.view(nil) != nil {
			t.Fatal("none is left")
		}
	})

	t.Run("the guard", func(t *testing.T) {
		q, open := asked(t)
		q.current.since = now.Add(-time.Minute)
		if got := q.key(said, enter, time.Hour, open); got.answer != nil || got.passed {
			t.Fatalf("too soon: %+v", got)
		}
		if !q.current.since.After(now.Add(-time.Minute)) {
			t.Fatal("the guard does not start again")
		}
		if got := press(q, open, enter); got.answer == nil || *got.answer.Confirmed {
			t.Fatalf("after it: %+v", got)
		}
	})

	t.Run("Tab keeps what was written", func(t *testing.T) {
		q, open := asked(t)
		if got := press(q, open, tab); !got.passed || q.id() != "texto" || q.current.box.Text() != "antes" {
			t.Fatalf("Tab: %+v on %q", got, q.id())
		}
		press(q, open, rune_("!"), tab, tab, tab)
		if q.id() != "texto" || q.current.box.Text() != "antes!" {
			t.Fatalf("back: %q with %q", q.id(), q.current.box.Text())
		}
		if got := press(q, open, enter); got.answer == nil || got.answer.Value != "antes!" {
			t.Fatalf("answer: %+v", got)
		}
		if got := press(q, open[1:2], tab); got.passed {
			t.Fatal("there is no other one")
		}
	})

	t.Run("an answer of one's own", func(t *testing.T) {
		q, open := asked(t)
		press(q, open, tab, tab)
		got := press(q, open, down, down, enter, rune_("tres"), enter)
		if got.answer == nil || !got.answer.Cancelled || got.own != "tres" {
			t.Fatalf("own: %+v", got)
		}
	})

	t.Run("asked again", func(t *testing.T) {
		q, open := asked(t)
		press(q, open, tab, rune_("!"), tab)
		q.reasked("texto")
		if q.id() != "lista" {
			t.Fatalf("another one that is current stays: %q", q.id())
		}
		press(q, open, tab, tab)
		if q.current.box.Text() != "antes" {
			t.Fatalf("what was written is forgotten: %q", q.current.box.Text())
		}
		q.replied()
		q.reasked("texto")
		if q.id() != "" || len(q.openIn(conversation, false)) != 3 {
			t.Fatalf("open again: %q current", q.id())
		}
	})
}
