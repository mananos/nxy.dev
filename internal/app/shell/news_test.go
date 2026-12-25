package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

type updates func(context.Context) string

func (u updates) Newer(ctx context.Context) string { return u(ctx) }

func (u updates) Offer(context.Context) (Offer, error) { return Offer{}, nil }

// startNews is a shell that asks u for a new version.
func startNews(t *testing.T, u func(*world, context.Context) string) *world {
	t.Helper()
	w := &world{t: t, screen: &screen{input: make(chan []byte)}, done: make(chan error, 1), engine: &engine{
		sent: make(chan string, 10), results: make(chan error),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	config := Config{Screen: w.screen, Chat: w.engine, Words: words.New("es"), NoColor: true, Guard: -1,
		Updates: updates(func(ctx context.Context) string { return u(w, ctx) })}
	go func() { w.done <- Run(ctx, config) }()
	return w
}

func TestNews(t *testing.T) {
	line := words.New("es").Say("shell.news", "version", "3.1.0")
	has := func(text string) func(string) bool {
		return func(s string) bool { return strings.Contains(s, text) }
	}
	hasNot := func(text string) func(string) bool {
		return func(s string) bool { return !strings.Contains(s, text) }
	}

	t.Run("after the first screen, in a line that goes with a message", func(t *testing.T) {
		drawn := make(chan bool, 1)
		w := startNews(t, func(w *world, _ context.Context) string {
			drawn <- strings.TrimSpace(w.screen.visible()) != ""
			return "3.1.0"
		})
		select {
		case was := <-drawn:
			if !was {
				t.Error("asked before the first screen")
			}
		case <-time.After(wait):
			t.Fatal("never asked")
		}
		w.until(line, has(line))
		if !strings.Contains(line, "3.1.0") || !strings.Contains(line, "/update") {
			t.Errorf("line: %q", line)
		}
		w.type_("hola\r")
		w.gets("hola")
		w.until("without the line", hasNot(line))
		w.accept(nil)
	})

	t.Run("another hint goes first", func(t *testing.T) {
		answer := make(chan string)
		w := startNews(t, func(*world, context.Context) string { return <-answer })
		w.type_("\x03")
		hint := words.New("es").Say("shell.leave_hint")
		w.until(hint, has(hint))
		answer <- "3.1.0"
		time.Sleep(100 * time.Millisecond)
		if got := w.screen.visible(); strings.Contains(got, line) || !strings.Contains(got, hint) {
			t.Errorf("over the hint:\n%s", got)
		}
		w.until(line, has(line)) // once the hint is gone
	})

	t.Run("it holds neither the keys nor the way out", func(t *testing.T) {
		w := startNews(t, func(_ *world, ctx context.Context) string {
			<-ctx.Done()
			return ""
		})
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.type_("\x03")
		w.type_("\x03")
		w.leaves()
	})

	t.Run("with nothing new it says nothing", func(t *testing.T) {
		done := make(chan struct{})
		w := startNews(t, func(*world, context.Context) string {
			defer close(done)
			return ""
		})
		select {
		case <-done:
		case <-time.After(wait):
			t.Fatal("never asked")
		}
		w.type_("abc")
		w.until("abc", has("abc"))
		if got := w.screen.visible(); strings.Contains(got, "/update") {
			t.Errorf("says:\n%s", got)
		}
	})
}
