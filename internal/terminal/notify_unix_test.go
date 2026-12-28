//go:build linux || darwin

package terminal

import (
	"strings"
	"testing"
)

func TestTitleSequences(t *testing.T) {
	var asked strings.Builder
	term := &Terminal{control: &asked, lease: &reading{}}
	term.window = newWindow(term)
	term.Title("uno")
	term.Chime("soft")
	term.untitle()
	term.untitle()
	if want := "\x1b[22;0t\x1b]0;uno\a\a\x1b[23;0t"; asked.String() != want {
		t.Fatalf("asked %q, want %q", asked.String(), want)
	}
}

// TestTones: with only the bell, the tones differ by how many times it rings.
func TestTones(t *testing.T) {
	for tone, rings := range map[string]int{"soft": 1, "double": 2, "low": 3, "": 1} {
		var asked strings.Builder
		term := &Terminal{control: &asked, lease: &reading{}}
		term.window = newWindow(term)
		term.Chime(tone)
		if want := strings.Repeat("\a", rings); asked.String() != want {
			t.Errorf("%q asked %q, want %q", tone, asked.String(), want)
		}
	}
}
