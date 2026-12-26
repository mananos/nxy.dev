package shell

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestModelProvider(t *testing.T) {
	s := startSigning(t, "es", succeeds, nil)
	s.type_("/model\r")
	s.expect("usado")
	got := s.frame()
	if !strings.Contains(got, "Puesto") || strings.Contains(got, "puesto") {
		t.Errorf("the provider is not told by its name:\n%s", got)
	}

	t.Run("opened first in the middle of a turn", func(t *testing.T) {
		s := startSigning(t, "es", succeeds, nil)
		s.happen(chat.Event{Type: chat.Model, Model: "puesto/usado"})
		// the names are read at rest, before the turn
		for end := time.Now().Add(time.Second); len(s.engine.refreshed()) == 0 && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond)
		s.happen(chat.Event{Type: chat.TurnStarted})
		s.type_("/model\r")
		s.expect("Puesto")
		if got := s.engine.refreshed(); len(got) != 1 {
			t.Errorf("the providers were not read once: %q", got)
		}
	})
}

// exploding is an engine whose command breaks when it is sent.
type exploding struct{ *engine }

func (exploding) Commands() ([]chat.CommandInfo, error) {
	return []chat.CommandInfo{{Name: "revisar"}}, nil
}

func (exploding) Send(string, ...chat.Image) error { panic("se rompió el motor") }

func TestCommandPanic(t *testing.T) {
	w := &world{t: t, screen: &screen{input: make(chan []byte)}, engine: newEngine()}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	got := make(chan any, 1)
	go func() {
		defer func() { got <- recover() }()
		_ = Run(ctx, Config{Screen: w.screen, Chat: exploding{w.engine}, Words: words.New("es"), NoColor: true})
	}()
	w.type_("/revisar\r")
	select {
	case p := <-got:
		if !strings.Contains(fmt.Sprint(p), "se rompió el motor") {
			t.Fatalf("left with %v", p)
		}
	case <-time.After(wait):
		t.Fatal("the shell goes on")
	}
	// the terminal was given back before
	if !strings.Contains(string(w.screen.out), fullOff) {
		t.Error("the terminal was not given back")
	}
}
