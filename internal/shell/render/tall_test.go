package render

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestBoxTall(t *testing.T) {
	es := words.New("es")
	var numbered []string
	for i := 1; i <= 30; i++ {
		numbered = append(numbered, fmt.Sprintf("renglón%02d", i))
	}
	text := strings.Join(numbered, "\n")
	paint := func(height, cursor int, text string) string {
		s := newScreen(t, 60, height)
		s.write((&Painter{Words: es}).Paint(View{Words: es, Width: 60, Height: height, Text: text, Cursor: cursor}))
		return s.text()
	}
	for _, c := range []struct{ height, rows int }{{40, 12}, {12, 5}} {
		got := paint(c.height, len(text), text)
		if n := strings.Count(got, "renglón"); n != c.rows {
			t.Errorf("height %d: %d rows of the box, want %d:\n%s", c.height, n, c.rows, got)
		}
		mustContain(t, got, "renglón30", es.Say("shell.box.hidden", "above", 30-c.rows, "below", 0))
	}
	got := paint(40, 0, text)
	mustContain(t, got, "renglón01", es.Say("shell.box.hidden", "above", 0, "below", 18))

	// few rows are all seen, with nothing to tell
	if got := paint(40, 0, "uno\ndos"); strings.Contains(got, "↓") {
		t.Errorf("nothing is left out:\n%s", got)
	}

	// words are not cut
	words := strings.TrimSpace(strings.Repeat("palabra ", 20))
	for _, l := range strings.Split(paint(40, len(words), words), "\n") {
		for _, w := range strings.Fields(l) {
			if strings.HasPrefix(w, "pal") && w != "palabra" {
				t.Errorf("a word is cut: %q", l)
			}
		}
	}
}
