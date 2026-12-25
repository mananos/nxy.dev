package shell

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// downloads offers a version whose download lasts until release is closed.
type downloads struct{ release chan struct{} }

func (downloads) Newer(context.Context) string { return "" }

func (d downloads) Offer(context.Context) (Offer, error) {
	return Offer{Current: "1.0.0", Version: "9.9.9", Take: func(ctx context.Context) error {
		select {
		case <-d.release:
		case <-ctx.Done():
		}
		return nil
	}}, nil
}

func TestHintsLeave(t *testing.T) {
	const brief, long = 300 * time.Millisecond, 1500 * time.Millisecond
	es := words.New("es")
	open := func(t *testing.T, c Config) *world {
		t.Helper()
		c.Words, c.InfoFor, c.ErrorFor = es, brief, long
		return startWith(t, newEngine(), c)
	}
	has := func(text string) func(string) bool {
		return func(s string) bool { return strings.Contains(s, text) }
	}
	hasNot := func(text string) func(string) bool {
		return func(s string) bool { return !strings.Contains(s, text) }
	}

	t.Run("what only tells goes soon", func(t *testing.T) {
		w := open(t, Config{})
		usage := es.Say("shell.rename.usage")
		w.type_("/rename \r") // without the space the list would only complete it
		w.until(usage, has(usage))
		began := time.Now()
		w.until("without it", hasNot(usage))
		if took := time.Since(began); took >= long {
			t.Errorf("it took %v", took)
		}
	})

	t.Run("a failure stays longer, and goes too", func(t *testing.T) {
		w := open(t, Config{})
		unknown := es.Say("shell.unknown_command", "command", "nada")
		w.type_("/nada\r")
		w.until(unknown, has(unknown))
		time.Sleep(2 * brief)
		if got := w.frame(); !strings.Contains(got, unknown) {
			t.Fatalf("it went as soon as the rest:\n%s", got)
		}
		w.until("without it", hasNot(unknown))
	})

	t.Run("what is under way stays until it ends", func(t *testing.T) {
		d := downloads{make(chan struct{})}
		w := open(t, Config{Updates: d})
		under := es.Say("shell.update.downloading", "version", "9.9.9")
		yes := es.Say("shell.update.yes")
		w.type_("/update\r")
		w.until(yes, has(yes))
		w.type_("\x1b[A")
		w.type_("\r")
		w.until(under, has(under))
		time.Sleep(long + brief)
		if got := w.frame(); !strings.Contains(got, under) {
			t.Fatalf("it went before the download ended:\n%s", got)
		}
		w.type_("hola\r") // a message does not take it away
		w.until("the message sent", func(s string) bool { return strings.Contains(s, "hola") && strings.Contains(s, under) })
		close(d.release)
		w.until("without it", hasNot(under))
	})
}
