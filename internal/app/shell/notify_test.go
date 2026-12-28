package shell

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func (s *screen) Title(title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.titles = append(s.titles, title)
	s.order = append(s.order, "title "+title)
}

func (s *screen) Chime(tone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chimes++
	s.tones = append(s.tones, tone)
}

func (q *quiet) Title(string) { q.titles.Add(1) }
func (q *quiet) Chime(string) {}

func (s *screen) notified() (titles []string, chimes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.titles), s.chimes
}

// titled waits for the title of the window to be want.
func (w *world) titled(want string) {
	w.t.Helper()
	for end := time.Now().Add(wait); ; time.Sleep(5 * time.Millisecond) {
		titles, _ := w.screen.notified()
		if len(titles) > 0 && titles[len(titles)-1] == want {
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("title %q, want %q", titles, want)
		}
	}
}

func (w *world) chimed(want int) {
	w.t.Helper()
	time.Sleep(50 * time.Millisecond)
	if _, got := w.screen.notified(); got != want {
		w.t.Fatalf("%d sounds, want %d", got, want)
	}
}

func TestNotify(t *testing.T) {
	const (
		idle    = "nxy · nxy.dev"
		working = "trabajando · nxy.dev"
		waiting = "te espera · nxy.dev"
		done    = "terminó · nxy.dev"
	)
	began, ended := chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.TurnEnded, Result: chat.Done}
	said := chat.Event{Type: chat.User, ID: "u", Text: "hola"}
	question := chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "ls"}}

	// working is a shell with a turn under way
	busy := func(t *testing.T, c Config) *world {
		t.Helper()
		c.Project = "nxy.dev"
		w := startWith(t, newEngine(), c)
		w.titled(idle)
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.happen(began, said)
		w.titled(working)
		return w
	}

	t.Run("the states, each title written once, and a sound at each end and question", func(t *testing.T) {
		w := busy(t, Config{Alerts: Alerts{Away: -1}})
		w.chimed(0)
		w.happen(question)
		w.titled(waiting)
		w.chimed(1)
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: "una"}, chat.Event{Type: chat.Text, ID: "t", Delta: " dos"})
		w.chimed(1)
		w.type_("1\r")
		w.titled(working)
		w.happen(ended)
		w.titled(done)
		w.chimed(2)
		w.happen(chat.Event{Type: chat.Notice, Level: "info", Text: "algo"})
		w.chimed(2)
		titles, _ := w.screen.notified()
		if want := []string{idle, working, waiting, working, done}; !slices.Equal(titles, want) {
			t.Fatalf("titles %q, want %q", titles, want)
		}
	})

	t.Run("a turn that failed is said so, until another thing ends", func(t *testing.T) {
		w := busy(t, Config{Alerts: Alerts{Away: -1}})
		w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: "se rompió"})
		w.titled("falló · nxy.dev")
		w.expect("Falló")
		if strings.Contains(w.frame(), "Listo") {
			t.Fatalf("a failed turn is not ready:\n%s", w.frame())
		}
		w.type_("/compact\r")
		w.gets(compacting)
		w.accept(nil)
		w.titled(done)
	})

	t.Run("no sound with a key in the last 10 s", func(t *testing.T) {
		w := busy(t, Config{})
		w.happen(question)
		w.titled(waiting)
		w.happen(ended)
		w.titled(done)
		w.chimed(0)
	})

	t.Run("a sound once that long went by without keys", func(t *testing.T) {
		w := busy(t, Config{Alerts: Alerts{Away: 200 * time.Millisecond}})
		time.Sleep(300 * time.Millisecond)
		w.happen(ended)
		w.titled(done)
		w.chimed(1)
	})

	t.Run("no sound for what the person stopped", func(t *testing.T) {
		w := busy(t, Config{Alerts: Alerts{Away: -1}})
		w.type_("\x1b")
		w.asked()
		w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		w.engine.stopped <- chat.Pending{}
		w.titled(done)
		w.chimed(0)
		// the next one does
		w.type_("\x15otro\r")
		w.gets("otro")
		w.accept(nil)
		w.happen(began)
		w.titled(working)
		w.happen(ended)
		w.titled(done)
		w.chimed(1)
	})

	t.Run("turned off, only the title", func(t *testing.T) {
		w := busy(t, Config{Alerts: Alerts{Away: -1, Mute: true}})
		w.happen(question)
		w.titled(waiting)
		w.happen(ended)
		w.titled(done)
		w.chimed(0)
	})

	t.Run("the title is written again after /login lends the terminal", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, func(c *Config) { c.Project = "nxy.dev" })
		s.titled(idle)
		s.type_("/login\r")
		s.expect("Solo Clave")
		s.type_("\x1b[B\x1b[B\r")
		s.entered("solo key")
		s.expect("Entraste a Solo Clave.")
		s.screen.mu.Lock()
		defer s.screen.mu.Unlock()
		lent := slices.Index(s.screen.order, "lend")
		if lent < 0 || !slices.Contains(s.screen.order[lent:], "title "+idle) {
			t.Fatalf("%q", s.screen.order)
		}
	})

	t.Run("without a project the title is whole", func(t *testing.T) {
		w := &world{t: t, screen: &screen{input: make(chan []byte)}, done: make(chan error, 1)}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go func() {
			w.done <- Run(ctx, Config{Screen: w.screen, Chat: newEngine(), Words: words.New("es"), NoColor: true})
		}()
		w.titled("nxy")
	})
}
