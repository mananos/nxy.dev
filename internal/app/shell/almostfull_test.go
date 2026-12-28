package shell

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func (w *world) toned(want ...string) {
	w.t.Helper()
	time.Sleep(50 * time.Millisecond)
	w.screen.mu.Lock()
	defer w.screen.mu.Unlock()
	if !slices.Equal(w.screen.tones, want) {
		w.t.Fatalf("tones %q, want %q", w.screen.tones, want)
	}
}

func TestNotifyTones(t *testing.T) {
	question := chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "ls"}}
	for _, c := range []struct {
		name                  string
		alerts                Alerts
		waiting, done, failed string
	}{
		{"the usual ones", Alerts{Away: -1}, "double", "soft", "low"},
		{"the chosen ones", Alerts{Away: -1, Done: "double", Failed: "soft", Waiting: "low"}, "low", "double", "soft"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := startWith(t, newEngine(), Config{Project: "nxy.dev", Alerts: c.alerts})
			w.titled("nxy · nxy.dev")
			w.type_("hola\r")
			w.gets("hola")
			w.accept(nil)
			w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "hola"}, question)
			w.titled("te espera · nxy.dev")
			w.toned(c.waiting)
			w.type_("1\r")
			w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
			w.titled("terminó · nxy.dev")
			w.toned(c.waiting, c.done)
			w.happen(chat.Event{Type: chat.TurnStarted})
			w.titled("trabajando · nxy.dev")
			w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: "se rompió"})
			w.titled("falló · nxy.dev")
			w.toned(c.waiting, c.done, c.failed)
		})
	}
}

func TestAlmostFull(t *testing.T) {
	const said = "casi llena"
	// uses is what the engine says of the context; 0 is not known.
	uses := func(used, window, limit int) chat.Event {
		u := &chat.ContextUse{}
		for _, f := range []struct {
			to **int
			n  int
		}{{&u.Used, used}, {&u.Window, window}, {&u.Limit, limit}} {
			if f.n != 0 {
				*f.to = &f.n
			}
		}
		return chat.Event{Type: chat.Context, Context: u}
	}
	open := func(t *testing.T, a Alerts) *world {
		t.Helper()
		w := startWith(t, newEngine(), Config{Project: "nxy.dev", Alerts: a})
		w.titled("nxy · nxy.dev")
		return w
	}
	// told waits for the chat to have n notices.
	told := func(w *world, n int) {
		w.t.Helper()
		time.Sleep(100 * time.Millisecond)
		if f := w.frame(); strings.Count(f, said) != n {
			w.t.Fatalf("not %d notices:\n%s", n, f)
		}
	}

	t.Run("once each time it goes up past it", func(t *testing.T) {
		w := open(t, Alerts{Away: -1, AlmostFull: 80})
		w.happen(uses(50, 100, 0))
		told(w, 0)
		w.toned()
		w.happen(uses(85, 100, 0))
		w.expect("85%")
		told(w, 1)
		w.toned("double")
		w.happen(uses(90, 100, 0), uses(0, 100, 0), uses(92, 100, 0))
		told(w, 1)
		w.toned("double")
		w.happen(uses(40, 100, 0))
		// against the limit of the summing up, not the window
		w.happen(uses(81, 200, 100))
		w.expect("81%")
		told(w, 2)
		w.toned("double", "double")
	})

	t.Run("no sound if the person is there", func(t *testing.T) {
		w := open(t, Alerts{Away: time.Hour, AlmostFull: 80})
		w.happen(uses(80, 100, 0))
		w.expect(said)
		w.toned()
	})

	t.Run("0 turns it off, and without a size nothing is said", func(t *testing.T) {
		w := open(t, Alerts{Away: -1})
		w.happen(uses(99, 100, 0))
		told(w, 0)
		w = open(t, Alerts{Away: -1, AlmostFull: 80})
		w.happen(uses(99, 0, 0))
		told(w, 0)
		w.toned()
	})
}
