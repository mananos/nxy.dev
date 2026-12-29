package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/brief"
	"github.com/mananos/nxy.dev/v2/internal/app/conversation"
	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestShellTrimReachesPi: the Pi of the shell trims as shell.trim says, also when
// it changes with the chat open.
func TestShellTrimReachesPi(t *testing.T) {
	isolate(t)
	t.Setenv(shellTestVar, "1") // the node of the fake is this binary
	installFakePi(t)
	install, err := pi.Locate()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	launch := launchPi(chat.ModeYolo, true, true, nil, &install, &pi.Told{}, words.New("es"), brief.Memory{}, &lacking{})
	s, err := launch(conversation.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	// given runs a command of a long output and returns what the fake says the
	// model got of it
	given := func() string {
		t.Helper()
		if err := s.Send("recorta"); err != nil {
			t.Fatal(err)
		}
		said := ""
		late := time.After(30 * time.Second)
		for {
			select {
			case e := <-s.Events():
				switch e.Type {
				case chat.Text:
					said += e.Delta
				case chat.TurnEnded:
					return said
				}
			case <-late:
				t.Fatal("the turn does not end")
			}
		}
	}
	if got := given(); got != "llegan recortadas" {
		t.Errorf("with the trimming on: %q", got)
	}
	mustWrite(t, filepath.Join(dir, ".nxy", "config.json"), `{"shell":{"trim":false}}`)
	if got := given(); got != "llegan enteras" {
		t.Errorf("with shell.trim false: %q", got)
	}
}
