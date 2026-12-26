package shell

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// through returns once the shell is done with all it was given before, drawing
// included.
func (w *world) through() {
	w.t.Helper()
	w.type_("")
}

func TestKeyAtOnce(t *testing.T) {
	w := start(t)
	spoken(w)
	typed := ""
	for _, key := range strings.Split("abcdefgh", "") {
		typed += key
		w.type_(key)
		w.through()
		if got := w.frame(); !strings.Contains(got, "> "+typed) {
			t.Fatalf("%q waits to be drawn:\n%s", typed, got)
		}
	}
}

// longText is a text of many rows, that ends in FIN.
var longText = strings.Repeat("palabra ñandú ", 80) + "FIN"

// drawn are the frames written from the byte from on.
func (s *screen) drawn(from int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Count(string(s.out[from:]), "\x1b[?2026h")
}

func TestEvenText(t *testing.T) {
	for name, still := range map[string]bool{"it is spread over frames": false, "without animation it shows as it comes": true} {
		t.Run(name, func(t *testing.T) {
			w := &world{t: t, screen: &screen{input: make(chan []byte)}, engine: newEngine(), done: make(chan error, 1)}
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			go func() {
				w.done <- Run(ctx, Config{Screen: w.screen, Chat: w.engine, Words: words.New("es"), Guard: -1, NoAnimation: still})
			}()
			w.happen(chat.Event{Type: chat.TurnStarted})
			time.Sleep(100 * time.Millisecond)
			w.screen.mu.Lock()
			from := len(w.screen.out)
			w.screen.mu.Unlock()
			w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: longText})
			w.sees("FIN")
			switch n := w.screen.drawn(from); {
			case still && n != 1:
				t.Errorf("%d frames", n)
			case !still && n < 2:
				t.Errorf("all at once, in %d frames", n)
			}
		})
	}

	said := func() *shell {
		s := &shell{Config: Config{Words: words.New("es")}}
		s.chat.Apply(chat.Event{Type: chat.TurnStarted})
		s.chat.Apply(chat.Event{Type: chat.Text, ID: "t", Delta: longText})
		return s
	}
	began := time.Now()
	at := func(s *shell, d time.Duration) string {
		text := s.paced(s.chat, began.Add(d)).Items[0].Text
		if !utf8.ValidString(text) || !strings.HasPrefix(longText, text) {
			t.Fatalf("after %v: %q", d, text)
		}
		return text
	}

	t.Run("it grows and ends complete", func(t *testing.T) {
		s := said()
		last := 0
		for d := time.Duration(0); d < spread; d += 7 * time.Millisecond {
			n := len(at(s, d))
			if n < last || d == 0 && (n == 0 || n == len(longText)) {
				t.Fatalf("after %v: %d of %d, before %d", d, n, len(longText), last)
			}
			last = n
		}
		if got := at(s, spread); got != longText || s.pace.behind {
			t.Fatalf("behind %v: %q", s.pace.behind, got)
		}
		if s.chat.Items[0].Text != longText {
			t.Fatal("the conversation was cut")
		}
	})

	for name, then := range map[string]func(*shell){
		"the end of the turn": func(s *shell) { s.chat.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done}) },
		"a stop":              func(s *shell) { s.msgs.stopping = true },
		"a question":          func(s *shell) { s.asks.current = &asking{} },
		"what follows it": func(s *shell) {
			s.chat.Apply(chat.Event{Type: chat.ToolStarted, ID: "h", Tool: "read"})
		},
	} {
		t.Run(name+" shows all of it", func(t *testing.T) {
			s := said()
			at(s, 0)
			then(s)
			if got := at(s, time.Millisecond); got != longText || s.pace.behind {
				t.Fatalf("behind %v: %q", s.pace.behind, got)
			}
		})
	}
}
