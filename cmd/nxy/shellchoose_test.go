package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestShellChooseYes: a yes or no before the chat is chosen on a terminal, with
// the no marked, and typed when the input is a pipe.
func TestShellChooseYes(t *testing.T) {
	ask := yesNo{
		question: "shell.first.question", written: "shell.first.question_written",
		yes: "shell.first.yes", no: "shell.first.no",
		shown:  []string{"Node: falta"},
		detail: []string{"uno\n  dos", "tres\x1b[31m\x1b]0;x\a"},
	}

	t.Run("a pipe", func(t *testing.T) {
		for answer, want := range map[string]bool{
			"s\n": true, "Sí\r\n": true, "y\n": true, "yes": true,
			"": false, "\n": false, "n\n": false, "si no\n": false,
		} {
			var out strings.Builder
			got, err := chooseYes(strings.NewReader(answer), &out, words.New("es"), ask)
			if err != nil || got != want {
				t.Errorf("%q: %v, %v", answer, got, err)
			}
			// what was already shown is not said again
			if text := out.String(); strings.Contains(text, "Node: falta") || !strings.HasPrefix(text, "uno\n  dos\n") || !strings.HasSuffix(text, "¿Instalo? [s/N]\n") {
				t.Errorf("%q: it says %q", answer, text)
			}
		}
	})

	t.Run("on screen", func(t *testing.T) {
		for lang, want := range map[string]struct {
			question, yes, no, esc string
		}{
			"es": {"¿Instalo?", "Sí, instalarlo", "No", "Esc salir"},
			"en": {"Install?", "Yes, install it", "No", "Esc leave"},
		} {
			c := ask.choosing(nil, words.New(lang), canvas.NoColor)
			if c.Marked != 1 || !slices.Equal(c.Options, []string{want.yes, want.no}) {
				t.Errorf("%s: %d marked of %q", lang, c.Marked, c.Options)
			}
			q := &render.Question{Words: c.Words, NoColor: c.NoColor, Text: c.Text, Options: c.Options, Chosen: c.Marked, EscKeys: c.EscKeys}
			var screen strings.Builder
			for _, r := range q.Rows(100, 40) {
				for _, cell := range r {
					screen.WriteString(cell.Text)
				}
				screen.WriteString("\n")
			}
			got := screen.String()
			for _, text := range []string{want.question, "Node: falta", "uno", "  dos", "tres", "› " + want.no, want.yes, want.esc} {
				if !strings.Contains(got, text) {
					t.Errorf("%s: it lacks %q:\n%s", lang, text, got)
				}
			}
			if strings.ContainsAny(got, "\x1b\a") || strings.Contains(got, "[s/N]") || strings.Contains(got, "[y/N]") {
				t.Errorf("%s: %q", lang, got)
			}
		}
	})
}
