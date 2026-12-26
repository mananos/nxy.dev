package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// offering is Updates whose offer the test decides; taking is sent the context of
// each download, which ends with what comes in result.
type offering struct {
	offer  Offer
	err    error
	asked  chan struct{}
	taking chan context.Context
	result chan error
}

func newOffering(o Offer) *offering {
	return &offering{offer: o, asked: make(chan struct{}, 10), taking: make(chan context.Context, 10), result: make(chan error)}
}

func (o *offering) Newer(context.Context) string { return "" }

func (o *offering) Offer(context.Context) (Offer, error) {
	o.asked <- struct{}{}
	offer := o.offer
	offer.Take = func(ctx context.Context) error {
		o.taking <- ctx
		select {
		case err := <-o.result:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return offer, o.err
}

func (o *offering) taken(t *testing.T) context.Context {
	t.Helper()
	select {
	case ctx := <-o.taking:
		return ctx
	case <-time.After(wait):
		t.Fatal("nothing was downloaded")
		return nil
	}
}

func (o *offering) untaken(t *testing.T) {
	t.Helper()
	select {
	case <-o.taking:
		t.Fatal("it downloaded")
	case <-time.After(100 * time.Millisecond):
	}
}

func (o *offering) finish(t *testing.T, err error) {
	t.Helper()
	select {
	case o.result <- err:
	case <-time.After(wait):
		t.Fatal("no download waits")
	}
}

func TestUpdateCommand(t *testing.T) {
	es := words.New("es")
	const up = "\x1b[A"
	offer := Offer{Current: "3.0.0", Channel: "stable", Version: "3.1.0",
		Notes: []Note{{Version: "3.1.0", Text: "Charlas más rápidas."}}}
	question := es.Say("shell.update.title", "version", "3.1.0")
	done := "Listo: la 3.1.0"

	open := func(t *testing.T, o Offer) (*world, *offering) {
		t.Helper()
		u := newOffering(o)
		return startWith(t, newEngine(), Config{Updates: u}), u
	}
	// visible waits until all of texts are on the screen, and gone until none is.
	visible := func(w *world, texts ...string) {
		w.t.Helper()
		w.until(strings.Join(texts, " + "), func(seen string) bool {
			for _, text := range texts {
				if !strings.Contains(seen, text) {
					return false
				}
			}
			return true
		})
	}
	gone := func(w *world, texts ...string) {
		w.t.Helper()
		w.until("without "+strings.Join(texts, " + "), func(seen string) bool {
			for _, text := range texts {
				if strings.Contains(seen, text) {
					return false
				}
			}
			return true
		})
	}
	leave := func(w *world) {
		w.t.Helper()
		w.type_("\x03")
		w.type_("\x03")
		w.leaves()
	}

	t.Run("yes", func(t *testing.T) {
		w, u := open(t, offer)
		w.type_("/update\r")
		visible(w, es.Say("update.current", "version", "3.0.0", "channel", "stable"),
			es.Say("update.note", "version", "3.1.0"), "Charlas más rápidas.", question, es.Say("shell.update.yes"))
		u.untaken(t)
		w.type_(up + "\r")
		u.taken(t)
		visible(w, es.Say("shell.update.downloading", "version", "3.1.0"))
		u.finish(t, nil)
		visible(w, done, "--back")
		leave(w)
	})

	t.Run("no is what Enter says", func(t *testing.T) {
		w, u := open(t, offer)
		w.type_("/update\r")
		visible(w, question)
		w.type_("\r")
		visible(w, es.Say("update.declined"))
		gone(w, question, "Charlas más rápidas.")
		u.untaken(t)
		leave(w)
	})

	t.Run("typing moves nothing", func(t *testing.T) {
		for _, keys := range []string{"s", "y\x7f"} {
			w, u := open(t, offer)
			w.type_("/update\r")
			visible(w, question)
			w.type_(keys + "\r")
			visible(w, es.Say("update.declined"))
			u.untaken(t)
			leave(w)
		}
	})

	t.Run("esc closes both, and does not stop the turn", func(t *testing.T) {
		w, u := open(t, offer)
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.type_("/update\r")
		// the notes and the question are in one window, under its title
		visible(w, "╭─ "+question, "Charlas más rápidas.", es.Say("shell.update.no"))
		if strings.Contains(w.frame(), "╭─ "+es.Say("shell.update.page")) {
			t.Errorf("two frames:\n%s", w.frame())
		}
		w.type_("\x1b")
		gone(w, question, "Charlas más rápidas.")
		u.untaken(t)
		select {
		case <-w.engine.stops:
			t.Error("it stopped the turn")
		default:
		}
		leave(w)
	})

	t.Run("nothing to download", func(t *testing.T) {
		for key, o := range map[string]Offer{
			"update.latest":    {Current: "3.0.0", Channel: "stable"},
			"update.no_stable": {Current: "3.1.0-beta.1", Channel: "stable", NoStable: true},
		} {
			w, u := open(t, o)
			w.type_("/update\r")
			said := es.Say(key, "version", o.Current)
			visible(w, es.Say("update.current", "version", o.Current, "channel", "stable"), said[:20])
			if strings.Contains(w.frame(), es.Say("shell.update.yes")) {
				t.Errorf("%s asks:\n%s", key, w.frame())
			}
			u.untaken(t)
			leave(w)
		}
	})

	t.Run("a version without notes", func(t *testing.T) {
		o := offer
		o.Notes = []Note{{Version: "3.1.0", Link: "https://example.test/3.1.0"}}
		w, _ := open(t, o)
		w.type_("/update\r")
		visible(w, es.Say("update.note.link", "version", "3.1.0", "link", "https://example.test/3.1.0"), question)
		leave(w)
	})

	t.Run("it cannot ask", func(t *testing.T) {
		u := newOffering(Offer{})
		u.err = words.NewFault("update.limit")
		w := startWith(t, newEngine(), Config{Updates: u})
		w.type_("/update\r")
		visible(w, es.Say("update.limit")[:30])
		gone(w, es.Say("shell.update.looking"))
		leave(w)
	})

	t.Run("the download fails", func(t *testing.T) {
		w, u := open(t, offer)
		w.type_("/update\r")
		visible(w, question)
		w.type_(up + "\r")
		u.taken(t)
		u.finish(t, words.NewFault("update.sum"))
		visible(w, "No pude actualizar", "no coincide")
		w.type_("/update\r") // it can be tried again
		visible(w, question)
		leave(w)
	})

	t.Run("without Updates", func(t *testing.T) {
		w := startWith(t, newEngine(), Config{Install: "curl instalar | sh"})
		w.type_("/update\r")
		visible(w, "Esta copia de nxy", "curl instalar | sh")
		leave(w)
	})

	t.Run("messages and the way out go on while it downloads, one at a time", func(t *testing.T) {
		w, u := open(t, offer)
		w.type_("/update\r")
		visible(w, question)
		w.type_(up + "\r")
		ctx := u.taken(t)
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.type_("/update\r")
		visible(w, es.Say("shell.update.busy", "version", "3.1.0"))
		u.untaken(t)
		if len(u.asked) != 1 {
			t.Errorf("asked %d times", len(u.asked))
		}
		leave(w)
		select {
		case <-ctx.Done():
		case <-time.After(wait):
			t.Error("leaving does not end the download")
		}
	})

	t.Run("a question of the engine in the middle takes the keys", func(t *testing.T) {
		w, u := open(t, offer)
		w.type_("/update\r")
		visible(w, question)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Question, ID: "q",
			Question: &chat.Ask{Kind: chat.AskConfirm, Title: "¿Seguimos?"}})
		visible(w, "¿Seguimos?")
		gone(w, question)
		w.type_("\x1b")
		w.asked()
		u.untaken(t)
		w.engine.stopped <- chat.Pending{}
		w.happen(chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Cancelled: true}},
			chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		gone(w, question, "Charlas más rápidas.") // like every list, it does not come back
		w.type_("/update\r")
		visible(w, question, "Charlas más rápidas.")
		leave(w)
	})
}
