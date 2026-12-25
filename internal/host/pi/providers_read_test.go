package pi

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// TestProvidersAtOnce is the providers asked for twice at the same time: the
// shell reads them on opening while /login or /model may ask too.
func TestProvidersAtOnce(t *testing.T) {
	// ready is what a list read says of the provider "nuevo".
	type read struct {
		ready bool
		err   error
	}
	ask := func(s *Session, refresh string) <-chan read {
		done := make(chan read, 1)
		go func() {
			got, err := s.Providers(refresh)
			i := slices.IndexFunc(got, func(p chat.Provider) bool { return p.ID == "nuevo" })
			done <- read{i >= 0 && got[i].Ready, err}
		}()
		return done
	}
	of := func(t *testing.T, done <-chan read) read {
		t.Helper()
		select {
		case r := <-done:
			return r
		case <-time.After(testWait):
			t.Fatal("a read of the providers never ended")
			return read{}
		}
	}

	t.Run("each one gets its own list", func(t *testing.T) {
		// this Pi answers after it said the list of the next one
		c := open(t, Options{Env: []string{fakeModeVar + "=proveedores juntos"}})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		plain, again := ask(c.s, ""), ask(c.s, "nuevo")
		if got := of(t, plain); got.err != nil || got.ready {
			t.Errorf("without a refresh: %+v", got)
		}
		if got := of(t, again); got.err != nil || !got.ready {
			t.Errorf("with a refresh: %+v", got)
		}
	})

	t.Run("one that fails does not hold back the next", func(t *testing.T) {
		c := open(t, Options{Env: []string{fakeModeVar + "=proveedores mudo"}, timeout: time.Second})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		first, second := ask(c.s, ""), ask(c.s, "")
		a, b := of(t, first), of(t, second)
		if a.err == nil {
			a, b = b, a
		}
		if !errors.Is(a.err, ErrNoReply) || b.err != nil {
			t.Errorf("reads: %v and %v", a.err, b.err)
		}
	})

	t.Run("closing ends them all, and their controls", func(t *testing.T) {
		lock := filepath.Join(t.TempDir(), "claude.lock")
		t.Setenv(fakeClaudeLockVar, lock)
		t.Setenv(fakeClaudeVar, "cuelga")
		old := controlTimeout
		controlTimeout = time.Minute
		t.Cleanup(func() { controlTimeout = old })
		c := open(t, Options{})
		first, second := ask(c.s, ""), ask(c.s, "")
		if !appears(lock + lockTaken) {
			t.Fatal("the control did not run")
		}
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		// nothing of a read is left running once Close returned
		held, err := platform.TryLock(lock)
		if err != nil {
			t.Errorf("claude is still alive: %v", err)
		} else {
			_ = held.Unlock()
		}
		of(t, first)
		of(t, second)
	})
}
