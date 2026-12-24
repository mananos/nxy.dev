package canvas_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/screentest"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

func rows(style canvas.Style, texts ...string) [][]canvas.Cell {
	var out [][]canvas.Cell
	for _, s := range texts {
		out = append(out, canvas.Cells(s, style))
	}
	return out
}

func TestFrame(t *testing.T) {
	var plain canvas.Style
	setup := func(width, height int) (*canvas.Frame, *screentest.Screen, func([][]canvas.Cell, int, int) string) {
		f, s := &canvas.Frame{}, screentest.New(width, height)
		s.WriteString("\x1b[?1049h")
		return f, s, func(r [][]canvas.Cell, row, col int) string {
			t.Helper()
			w, h := s.Size()
			out := f.Paint(r, w, h, row, col)
			s.WriteString(out)
			if err := s.Err(); err != nil {
				t.Fatal(err)
			}
			for _, whole := range []string{"\x1b[J", "\x1b[0J", "\x1b[1J", "\x1b[2J", "\x1b[3J", "\x1bc"} {
				if strings.Contains(out, whole) {
					t.Errorf("erases the screen: %q", out)
				}
			}
			if out != "" && (!strings.HasPrefix(out, "\x1b[?2026h") || !strings.HasSuffix(out, "\x1b[?2026l")) {
				t.Errorf("not between the marks of synchronized output: %q", out)
			}
			return out
		}
	}

	t.Run("only the rows that changed", func(t *testing.T) {
		_, s, paint := setup(20, 4)
		paint(rows(plain, "uno", "dos largo", "tres", "cuatro"), 3, 2)
		if got := s.Text(); got != "uno\ndos largo\ntres\ncuatro" {
			t.Fatalf("screen:\n%s", got)
		}
		s.Touched()
		paint(rows(plain, "uno", "dos", "tres", "cuatro"), 3, 2)
		if got := s.Text(); got != "uno\ndos\ntres\ncuatro" {
			t.Errorf("screen:\n%s", got)
		}
		if got := s.Touched(); !slices.Equal(got, []int{1}) {
			t.Errorf("rows sent: %v", got)
		}
		if row, col := s.Cursor(); row != 3 || col != 2 {
			t.Errorf("cursor at %d,%d", row, col)
		}
		if s.CursorHidden() || !s.Mode(7) || s.Mode(2026) {
			t.Error("the terminal is not left as it was")
		}
		if out := paint(rows(plain, "uno", "dos", "tres", "cuatro"), 3, 2); out != "" {
			t.Errorf("nothing changed and it sends %q", out)
		}
		paint(rows(plain, "uno", "dos", "tres", "cuatro"), 0, 1)
		if got := s.Touched(); len(got) != 0 {
			t.Errorf("only the cursor moved, and it sends the rows %v", got)
		}
		paint(rows(plain, "uno"), -1, 0)
		if got := s.Text(); got != "uno" || !s.CursorHidden() {
			t.Errorf("rows that are gone, or the cursor, stay:\n%s", got)
		}
	})

	t.Run("a long answer", func(t *testing.T) {
		_, s, paint := setup(30, 10)
		var said []string
		for i := range 200 {
			said = append(said, fmt.Sprintf("renglón %d", i))
			view := said[max(0, len(said)-8):]
			paint(rows(plain, append([]string{"cabecera"}, view...)...), -1, 0)
			if slices.Contains(s.Touched(), 0) && i > 0 {
				t.Fatalf("the header is sent again at %d", i)
			}
		}
		mustContain(t, s.Text(), "cabecera\nrenglón 192\n", "renglón 199")
	})

	t.Run("full width, too wide and too many", func(t *testing.T) {
		_, s, paint := setup(6, 2)
		paint(rows(plain, "abcdef", "漢字漢字", "sobra"), -1, 0)
		if got := s.Text(); got != "abcdef\n漢字漢" {
			t.Errorf("screen:\n%s", got)
		}
		paint(rows(plain, "abcde漢", "a"), -1, 0)
		if got := s.Text(); got != "abcde\na" {
			t.Errorf("screen:\n%s", got)
		}
		if s.History() != "" {
			t.Errorf("scrolled: %q", s.History())
		}
	})

	t.Run("another size, and again from scratch", func(t *testing.T) {
		f, s, paint := setup(20, 3)
		paint(rows(plain, "uno", "dos", "tres"), -1, 0)
		s.Resize(10, 4)
		s.Touched()
		paint(rows(plain, "uno", "dos", "tres"), -1, 0)
		if got := s.Touched(); !slices.Equal(got, []int{0, 1, 2, 3}) {
			t.Errorf("after a resize it sends the rows %v", got)
		}
		s.WriteString("\x1b[?1049l\x1b[?1049h")
		f.Reset()
		paint(rows(plain, "uno", "dos", "tres"), -1, 0)
		if got := s.Text(); got != "uno\ndos\ntres" {
			t.Errorf("after Reset:\n%s", got)
		}
	})

	t.Run("colors", func(t *testing.T) {
		style := canvas.Style{Fg: canvas.Yellow, Bg: canvas.Card, Bold: true}
		for name, c := range map[string]struct {
			level canvas.Level
			want  canvas.Style
		}{
			"24 bits":  {canvas.TrueColor, style},
			"256":      {canvas.Color256, canvas.Style{Fg: canvas.Index(214), Bg: canvas.Index(233), Bold: true}},
			"no color": {canvas.NoColor, canvas.Style{Bold: true}},
		} {
			f, s, paint := setup(10, 2)
			f.Level = c.level
			paint(rows(style, "ab"), -1, 0)
			if got := s.Cell(0, 1).Style; got != c.want {
				t.Errorf("%s: %+v", name, got)
			}
			// what follows the text of a row is not painted with its background
			if got := s.Cell(0, 2).Style; got != (canvas.Style{}) {
				t.Errorf("%s: after the text %+v", name, got)
			}
		}
		if canvas.Background != canvas.RGB(0x0a0a0b) || canvas.Yellow != canvas.RGB(0xfdbf01) {
			t.Error("not the palette of the design")
		}
	})
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}
