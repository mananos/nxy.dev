package render

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

func TestCodeBlock(t *testing.T) {
	draw := func(width int, noColor bool, text string) (*Painter, *screen) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "1.0", Text: text},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		p := &Painter{Words: es, NoColor: noColor}
		s := newScreen(t, width, 30)
		s.write(p.Paint(View{Words: es, Chat: c, Width: width, Height: 30}))
		return p, s
	}
	// find is the row and the column of the first place a text is seen at.
	find := func(s *screen, text string) (int, int) {
		t.Helper()
		for y := range 30 {
			if before, _, ok := strings.Cut(s.Row(y), text); ok {
				return y, Width(before)
			}
		}
		t.Fatalf("no %q in:\n%s", text, s.text())
		return 0, 0
	}
	const block = "antes\n\n```go\nfunc Total() int { return 50000 } // fin\nx := \"a\"\n```\n\ndespués"

	t.Run("colors", func(t *testing.T) {
		_, s := draw(60, false, block)
		row, col := find(s, "func Total")
		for word, want := range map[string]canvas.Color{"func": canvas.Keyword, "Total": canvas.Name,
			"50000": canvas.Number, "// fin": canvas.Faint} {
			y, x := find(s, word)
			if got := s.Cell(y, x).Style.Fg; got != want {
				t.Errorf("%s: %v", word, got)
			}
		}
		if y, x := find(s, `"a"`); s.Cell(y, x).Style.Fg != canvas.Literal {
			t.Errorf("text: %v", s.Cell(y, x).Style.Fg)
		}
		// behind the block, even, from its padding to the end of its rows
		top, at := find(s, "go")
		if top != row-1 || at <= col+20 {
			t.Errorf("the language is not over the block, at the right: row %d col %d\n%s", top, at, s.text())
		}
		for y := top; y <= row+2; y++ {
			for _, x := range []int{col - 2, col, col + 30, at} {
				if got := s.Cell(y, x).Style.Bg; got != canvas.CodeBg {
					t.Errorf("behind row %d col %d: %v", y, x, got)
				}
			}
			if got := s.Cell(y, col-3).Style.Bg; got == canvas.CodeBg {
				t.Errorf("row %d: behind reaches the margin", y)
			}
		}
		for _, y := range []int{top - 1, row + 3} {
			if s.Cell(y, col).Style.Bg == canvas.CodeBg {
				t.Errorf("row %d is not of the block", y)
			}
		}
		if strings.Contains(s.text(), "```") {
			t.Errorf("fences are shown:\n%s", s.text())
		}
	})

	t.Run("an unknown language", func(t *testing.T) {
		_, s := draw(60, false, "```zzz\nreturn 1\n```")
		y, x := find(s, "return 1")
		if st := s.Cell(y, x).Style; st.Bg != canvas.CodeBg || st.Fg != canvas.Text {
			t.Errorf("style: %+v", st)
		}
		find(s, "zzz")
	})

	t.Run("a long line", func(t *testing.T) {
		long := "    total := suma(uno, dos, tres) + " + strings.Repeat("x", 70) + " // el final del renglón"
		p, s := draw(40, false, "```go\n"+long+"\nfin()\n```")
		find(s, "renglón")
		p.Press(p.left, p.top)
		if got := p.Release(39, p.top+p.room-1); got != long+"\nfin()" {
			t.Errorf("copied %q", got)
		}
	})

	t.Run("without color", func(t *testing.T) {
		_, s := draw(60, true, block)
		for _, want := range []string{"go", "func Total() int { return 50000 } // fin", `x := "a"`} {
			y, x := find(s, want)
			if st := s.Cell(y, x).Style; st.Bg != 0 || st.Fg != 0 {
				t.Errorf("%q: %+v", want, st)
			}
		}
	})

	t.Run("what stays in the terminal", func(t *testing.T) {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Text, ID: "1.0", Text: block},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		mustContain(t, left(t, &Painter{Words: es}, c, 60), "go", `x := "a"`)
	})
}
