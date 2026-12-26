package shell

import (
	"errors"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestInstalls(t *testing.T) {
	said := words.New("es")

	t.Run("one install and one download at a time", func(t *testing.T) {
		i := &installs{}
		done, ok := i.install("Claude")
		if !ok {
			t.Fatal("there was none under way")
		}
		if _, again := i.install("Gemini"); again || i.installing != "Claude" {
			t.Fatalf("a second one started: %q", i.installing)
		}
		if !i.download("3.1.0") {
			t.Fatal("a download does not wait for an install")
		}
		if i.download("3.2.0") || i.downloading != "3.1.0" {
			t.Fatalf("a second one started: %q", i.downloading)
		}
		done()
		if name := i.installed(nil); name != "Claude" || i.installing != "" {
			t.Fatalf("it ended: %q, %q", name, i.installing)
		}
		i.downloaded()
		if !i.download("3.2.0") {
			t.Fatal("the other one ended")
		}
	})

	t.Run("what is under way is said", func(t *testing.T) {
		i := &installs{}
		is := func(want string) {
			t.Helper()
			if got := i.ongoing(said); got != want {
				t.Fatalf("%q, not %q", got, want)
			}
		}
		is("")
		i.download("3.1.0")
		is(said.Say("shell.update.downloading", "version", "3.1.0"))
		done, _ := i.install("Claude")
		is(said.Say("shell.supply.installing", "provider", "Claude")) // the install first
		done()
		i.installed(nil)
		is(said.Say("shell.update.downloading", "version", "3.1.0"))
		i.downloaded()
		is("")
	})

	t.Run("a stale engine that fails to restart is tried again", func(t *testing.T) {
		i := &installs{}
		var restarts int
		broken := errors.New("no arranca")
		var answer error
		reload := i.reload(func() error { restarts++; return answer })
		check := func(want error, times int) {
			t.Helper()
			if err := reload(); err != want || restarts != times {
				t.Fatalf("%v after %d restarts, not %v after %d", err, restarts, want, times)
			}
		}
		check(nil, 0) // nothing was installed
		done, _ := i.install("Claude")
		done()
		i.installed(broken)
		check(nil, 0) // a failed install changes nothing
		done, _ = i.install("Claude")
		done()
		i.installed(nil)
		answer = broken
		check(broken, 1)
		answer = nil
		check(nil, 2)
		check(nil, 2)
	})

	t.Run("leaving waits for the install, but not forever", func(t *testing.T) {
		i := &installs{}
		i.wait(time.Hour) // nothing under way
		done, _ := i.install("Claude")
		began := time.Now()
		i.wait(20 * time.Millisecond)
		if waited := time.Since(began); waited < 20*time.Millisecond {
			t.Fatalf("it did not wait: %v", waited)
		}
		go done()
		i.wait(time.Hour)
	})

	t.Run("what is left until someone signs in", func(t *testing.T) {
		s := &signingIn{}
		s.offer(true)
		if !s.noProvider {
			t.Fatal("there is no provider")
		}
		if !s.done() || s.noProvider {
			t.Fatal("the sessions follow that login")
		}
		if s.done() {
			t.Fatal("only that one")
		}
		models := []chat.ModelInfo{{Provider: "alfa", ID: "uno"}}
		if !s.usable("alfa/uno", models) || s.usable("alfa/dos", models) {
			t.Fatal("only a model that is listed")
		}
		s.unusable = true
		if s.usable("alfa/uno", models) {
			t.Fatal("it cannot be used")
		}
	})
}
