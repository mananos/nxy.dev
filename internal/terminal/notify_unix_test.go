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
	term.Chime()
	term.untitle()
	term.untitle()
	if want := "\x1b[22;0t\x1b]0;uno\a\a\x1b[23;0t"; asked.String() != want {
		t.Fatalf("asked %q, want %q", asked.String(), want)
	}
}
