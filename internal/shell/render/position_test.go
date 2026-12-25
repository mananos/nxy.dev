package render

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// barOf are what is on column x of the screen where the bar is: the track and the
// thumb, a letter each, from the first row of them to the last.
func barOf(s *screen, height, x int) string {
	var out strings.Builder
	for y := range height {
		r := []rune(s.Row(y))
		switch {
		case x < len(r) && r[x] == '│':
			out.WriteByte('-')
		case x < len(r) && r[x] == '┃':
			out.WriteByte('#')
		}
	}
	return out.String()
}

// paragraphs is a conversation of n answers of one row.
func paragraphs(n int) chat.Chat {
	var c chat.Chat
	for i := range n {
		c.Items = append(c.Items, chat.Item{Kind: chat.KindText, Text: fmt.Sprintf("linea %d", i)})
	}
	return c
}

func TestPosition(t *testing.T) {
	const height = 26
	for _, width := range []int{84, 150} {
		c := paragraphs(200)
		p := &Painter{Words: es}
		s := newScreen(t, width, height)
		v := View{Words: es, Project: "tienda", Chat: c, Title: "t", Width: width, Height: height}
		var x int
		paint := func() string {
			s.write(p.Paint(v))
			x = p.left + p.width + 1
			return barOf(s, p.top+p.room, x)
		}

		got := paint()
		if len(p.talk.cut) > 3*p.room {
			t.Errorf("%d: %d items were cut to draw the bar", width, len(p.talk.cut))
		}
		if len(got) != p.room || !strings.HasSuffix(got, "#") || !strings.HasPrefix(got, "-") {
			t.Fatalf("%d: at the end the bar is %q over %d rows:\n%s", width, got, p.room, s.text())
		}
		if v.paneled = width >= panelFrom; v.paneled && !strings.Contains(s.Row(p.top), "│") {
			t.Errorf("%d: no leash beside the bar: %q", width, s.Row(p.top))
		}

		// what is marked and copied leaves it out
		p.Press(p.left, p.top)
		p.Drag(width-1, p.top+2)
		s.write(p.Paint(v))
		if copied := p.Release(width-1, p.top+2); copied == "" || strings.ContainsAny(copied, "│┃") {
			t.Errorf("%d: copied %q", width, copied)
		}

		p.Scroll(-200)
		got = paint()
		if len(got) != p.room || strings.HasPrefix(got, "#") || strings.HasSuffix(got, "#") || !strings.Contains(got, "#") {
			t.Errorf("%d: in the middle the bar is %q", width, got)
		}
		p.Scroll(-100000)
		if got = paint(); !strings.HasPrefix(got, "#") || !strings.HasSuffix(got, "-") {
			t.Errorf("%d: at the start the bar is %q", width, got)
		}
		p.Bottom()
		if got = paint(); !strings.HasSuffix(got, "#") || !strings.HasPrefix(got, "-") {
			t.Errorf("%d: back at the end the bar is %q", width, got)
		}

		// all of it fits: there is none
		p.Reset()
		v.Chat = paragraphs(3)
		if got = paint(); got != "" {
			t.Errorf("%d: a bar with all in view: %q\n%s", width, got, s.text())
		}
	}
}
