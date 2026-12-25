package canvas_test

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/screentest"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

func TestFrameSpan(t *testing.T) {
	var plain canvas.Style
	f, s := &canvas.Frame{}, screentest.New(30, 3)
	paint := func(texts ...string) string {
		t.Helper()
		out := f.Paint(rows(plain, texts...), 30, 3, -1, 0)
		s.WriteString(out)
		if err := s.Err(); err != nil {
			t.Fatal(err)
		}
		if got, want := s.Text(), strings.TrimRight(strings.Join(texts, "\n"), " \n"); got != want {
			t.Fatalf("screen:\n%q, want %q", got, want)
		}
		return out
	}
	sends := func(out, with string, without ...string) {
		t.Helper()
		if !strings.Contains(out, with) {
			t.Errorf("missing %q in %q", with, out)
		}
		for _, w := range without {
			if strings.Contains(out, w) {
				t.Errorf("sends %q again: %q", w, out)
			}
		}
	}

	paint("antes uno despues", "ab漢cd", "hola mundo")
	sends(paint("antes dos despues", "ab漢cd", "hola mundo"), "\x1b[1;7Hdos", "antes", "despues", "mundo")
	// a wide letter is sent whole, also when only half of it is taken
	sends(paint("antes dos despues", "ab字cd", "hola mundo"), "\x1b[2;3H字", "ab", "cd")
	sends(paint("antes dos despues", "ab x cd", "hola mundo"), "\x1b[2;3H x", "ab", "hola")
	sends(paint("antes dos despues", "ab漢 cd", "hola mundo"), "\x1b[2;3H漢", "ab")
	// what is no longer there is erased, not sent
	sends(paint("antes dos despues", "ab漢 cd", "hola"), "\x1b[K", "hola")

	// only the style of a cell changed
	lit := rows(plain, "antes dos despues", "ab漢 cd", "hola")
	lit[0][6].Style.Bold = true
	out := f.Paint(lit, 30, 3, -1, 0)
	sends(out, "\x1b[1;7H\x1b[1md\x1b[0m", "antes", "os")
}
