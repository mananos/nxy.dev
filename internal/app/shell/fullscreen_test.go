package shell

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// left checks that the terminal is as it was, with the conversation on it and
// without the box.
func (s *screen) left(t *testing.T, conversation ...string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown.Alternate() || s.shown.CursorHidden() || s.shown.Mode(1002) || s.shown.Mode(1006) || s.shown.KeysAsked() {
		t.Fatalf("not as it was: alternate %v, cursor hidden %v, mouse %v %v", s.shown.Alternate(),
			s.shown.CursorHidden(), s.shown.Mode(1002), s.shown.Mode(1006))
	}
	all := s.shown.History() + "\n" + s.shown.Text()
	for _, want := range conversation {
		if strings.Count(all, want) != 1 {
			t.Fatalf("%q is not once in:\n%s", want, all)
		}
	}
	for _, box := range []string{"\n>\n", "Ctrl+C otra vez"} {
		if strings.Contains(all+"\n", box) {
			t.Fatalf("the box is left (%q):\n%s", box, all)
		}
	}
	if err := s.shown.Err(); err != nil {
		t.Fatal(err)
	}
}

func (s *screen) alternate() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown != nil && s.shown.Alternate()
}

// sees waits for the screen to show all of it at once.
func (w *world) sees(texts ...string) {
	w.t.Helper()
	for end := time.Now().Add(wait); ; time.Sleep(5 * time.Millisecond) {
		got, all := w.screen.visible(), true
		for _, text := range texts {
			all = all && strings.Contains(got, text)
		}
		if all {
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("%q not seen:\n%s", texts, got)
		}
	}
}

func spoken(w *world) {
	w.t.Helper()
	w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "pregunta"},
		chat.Event{Type: chat.Text, ID: "t", Delta: "respuesta"}, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	w.sees("▌  pregunta", "respuesta")
}

// panics is an engine whose Send panics.
type panics struct{ *engine }

func (panics) Send(string, ...chat.Image) error { panic("se rompió el envío") }

func TestShellFullScreen(t *testing.T) {
	for name, keys := range map[string]string{"/exit": "/exit\r", "ctrl+c": "\x03\x03"} {
		t.Run("leaving by "+name+" leaves the terminal and the chat", func(t *testing.T) {
			w := start(t)
			spoken(w)
			if !w.screen.alternate() {
				t.Fatal("not on the full screen")
			}
			w.type_(keys)
			w.leaves()
			w.screen.left(t, "▌  pregunta", "respuesta")
		})
	}

	t.Run("an error drawing leaves the terminal", func(t *testing.T) {
		w := start(t)
		spoken(w)
		broken := errors.New("no se puede escribir")
		w.screen.mu.Lock()
		w.screen.broken = broken
		w.screen.mu.Unlock()
		w.type_("a")
		select {
		case err := <-w.done:
			if !errors.Is(err, broken) {
				t.Fatalf("returned %v", err)
			}
		case <-time.After(wait):
			t.Fatal("the shell did not leave")
		}
		if w.screen.alternate() {
			t.Fatal("left on the full screen")
		}
	})

	t.Run("a panic of what runs apart leaves the terminal and goes on", func(t *testing.T) {
		out := &screen{input: make(chan []byte)}
		e := newEngine()
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		recovered := make(chan any, 1)
		go func() {
			defer func() { recovered <- recover() }()
			_ = Run(ctx, Config{Screen: out, Chat: panics{e}, Words: words.New("es"), NoColor: true})
		}()
		out.input <- []byte("hola\r")
		select {
		case p := <-recovered:
			if !strings.Contains(fmt.Sprint(p), "se rompió el envío") {
				t.Fatalf("panic: %v", p)
			}
		case <-time.After(wait):
			t.Fatal("no panic")
		}
		out.left(t)
	})

	t.Run("a frame sends only what changed, one each 16 ms at most", func(t *testing.T) {
		w := start(t)
		spoken(w)
		w.screen.mu.Lock()
		from := len(w.screen.out)
		w.screen.shown.Touched()
		w.screen.mu.Unlock()
		w.type_("z")
		w.sees("> z")
		w.screen.mu.Lock()
		if rows := w.screen.shown.Touched(); len(rows) != 1 {
			t.Errorf("one key writes rows %v", rows)
		}
		w.screen.mu.Unlock()
		// and the next one does not wait for the time between frames
		w.type_("y")
		w.through()
		if got := w.frame(); !strings.Contains(got, "> zy") {
			t.Errorf("the key waits:\n%s", got)
		}
		w.screen.mu.Lock()
		from = len(w.screen.out)
		w.screen.mu.Unlock()
		began := time.Now()
		w.happen(chat.Event{Type: chat.TurnStarted})
		for i := range 100 {
			w.happen(chat.Event{Type: chat.Text, ID: "u", Delta: fmt.Sprintf("parte %d. ", i)})
			time.Sleep(2 * time.Millisecond)
		}
		w.sees("parte 99.")
		took := time.Since(began)
		w.screen.mu.Lock()
		defer w.screen.mu.Unlock()
		sent := string(w.screen.out[from:])
		if n, most := strings.Count(sent, "\x1b[?2026h"), int(took/(16*time.Millisecond))+3; n == 0 || n > most {
			t.Errorf("%d frames in %v, at most %d", n, took, most)
		}
		if strings.Contains(sent, "\x1b[2J") || strings.Contains(sent, "\x1b[J") {
			t.Errorf("the screen is erased: %q", sent)
		}
	})

	t.Run("a new size draws it all again, also a tiny one", func(t *testing.T) {
		w := start(t)
		spoken(w)
		w.type_("borrador")
		w.sees("> borrador")
		for _, size := range [][2]int{{60, 12}, {20, 5}, {100, 30}} {
			w.screen.mu.Lock()
			w.screen.cols, w.screen.rows = size[0], size[1]
			w.screen.shown.Resize(size[0], size[1])
			// what is left of the screen before
			_, _ = w.screen.shown.WriteString("\x1b[1;1Hresto\x1b[5;1Hresto")
			w.screen.mu.Unlock()
			for end := time.Now().Add(wait); strings.Contains(w.screen.visible(), "resto"); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("%v: leftovers:\n%s", size, w.screen.visible())
				}
			}
			w.sees("respuesta", "> borrador")
		}
	})

	t.Run("another program has the normal screen, and then it is all drawn again", func(t *testing.T) {
		lent := make(chan bool, 1)
		var s *signing
		s = startSigning(t, "es", func(e *signer, provider string) (Entered, error) {
			lent <- s.screen.alternate()
			return succeeds(e, provider)
		}, nil)
		spoken(s.world)
		s.type_("/login solo\r")
		s.entered("solo key")
		if <-lent {
			t.Fatal("lent on the full screen")
		}
		s.sees("▌  pregunta", "respuesta", "Entraste a Solo Clave.")
		if !s.screen.alternate() {
			t.Fatal("not back on the full screen")
		}
	})
}

// TestResizeBack: the console made smaller and bigger again, also between two
// looks at its size, leaves the whole screen at the last one.
func TestResizeBack(t *testing.T) {
	w := start(t)
	spoken(w)
	w.type_("borrador")
	w.sees("> borrador")
	for _, size := range [][2]int{{60, 12}, {100, 30}, {70, 20}} {
		w.screen.mu.Lock()
		w.screen.cols, w.screen.rows = size[0], size[1]
		w.screen.shown.Resize(size[0], size[1])
		_, _ = w.screen.shown.WriteString("\x1b[1;1Hresto")
		w.screen.mu.Unlock()
		for end := time.Now().Add(wait); strings.Contains(w.screen.visible(), "resto"); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%v: leftovers:\n%s", size, w.screen.visible())
			}
		}
		// smaller and back before the next look: the size is the same, but the
		// console cut what it showed
		w.screen.mu.Lock()
		w.screen.shown.Resize(20, 5)
		w.screen.shown.Resize(size[0], size[1])
		w.screen.mu.Unlock()
		w.sees("respuesta", "> borrador")
	}
}
