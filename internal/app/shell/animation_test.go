package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// running is a shell with colors, with a turn under way. sent is what it writes
// over d.
func running(t *testing.T, c Config) (w *world, sent func(d time.Duration) string) {
	t.Helper()
	w = &world{t: t, screen: &screen{input: make(chan []byte)}, engine: newEngine(), done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.Screen, c.Chat, c.Words, c.Guard = w.screen, w.engine, words.New("es"), -1
	go func() { w.done <- Run(ctx, c) }()
	w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "pregunta"},
		chat.Event{Type: chat.Text, ID: "t", Delta: "respuesta"})
	w.sees("respuesta")
	return w, func(d time.Duration) string {
		time.Sleep(150 * time.Millisecond) // what was on its way is drawn
		w.screen.mu.Lock()
		from := len(w.screen.out)
		w.screen.mu.Unlock()
		time.Sleep(d)
		w.screen.mu.Lock()
		defer w.screen.mu.Unlock()
		return string(w.screen.out[from:])
	}
}

func TestAnimation(t *testing.T) {
	w, sent := running(t, Config{})
	out := sent(time.Second)
	frames := strings.Count(out, "\x1b[?2026h")
	if frames < 4 || frames > 14 {
		t.Fatalf("%d frames in a second, one each 80 ms", frames)
	}
	if strings.Contains(out, "respuesta") || strings.Contains(out, "pregunta") {
		t.Errorf("what does not change is sent: %q", out)
	}
	if len(out)/frames > 800 {
		t.Errorf("%d bytes a frame: %q", len(out)/frames, out)
	}
	w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	if out := sent(400 * time.Millisecond); out != "" {
		t.Errorf("at rest it sends %q", out)
	}
}

func TestAnimationOff(t *testing.T) {
	for name, c := range map[string]Config{"by the config": {NoAnimation: true}, "without color": {NoColor: true}} {
		t.Run(name, func(t *testing.T) {
			_, sent := running(t, c)
			if out := sent(500 * time.Millisecond); out != "" {
				t.Errorf("it moves: %q", out)
			}
		})
	}
}
