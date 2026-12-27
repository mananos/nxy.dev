package render

import (
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// placed puts img where the nth "[" tag that is tag is in text.
func placed(text, tag string, img chat.Image) input.Placed {
	at := strings.LastIndex(text, tag)
	return input.Placed{Image: img, At: at, End: at + len(tag)}
}

// opening is p as the one Ctrl+G opens.
func opening(p input.Placed) input.Placed {
	p.Opens = true
	return p
}

func picture(width, height int, name string) chat.Image {
	return chat.Image{Picture: chat.Picture{Name: name, Width: width, Height: height}}
}

func TestImages(t *testing.T) {
	noColor := false
	draw := func(v View) (string, *screen) {
		t.Helper()
		if v.Words == nil {
			v.Words = es
		}
		if v.Width == 0 {
			v.Width = 90
		}
		if v.Height == 0 {
			v.Height = 30
		}
		s := newScreen(t, v.Width, v.Height)
		s.write((&Painter{Words: v.Words, NoColor: noColor}).Paint(v))
		return s.text(), s
	}
	underTalk := chat.Chat{Items: underway}
	// where the text is on the screen
	find := func(s *screen, row, text string) (int, int) {
		t.Helper()
		for y, r := range strings.Split(s.Text(), "\n") {
			if i := strings.Index(r, row); i >= 0 {
				if j := strings.Index(r, text); j >= 0 {
					return y, Width(r[:j])
				}
			}
		}
		t.Fatalf("no row with %q in:\n%s", row, s.Text())
		return 0, 0
	}
	gold := func(s *screen, row, text string) bool {
		t.Helper()
		y, x := find(s, row, text)
		return s.Cell(y, x).Style.Fg == canvas.Gold
	}

	// one, with the cursor behind its tag: its size and both keys
	text := "[imagen 1]"
	v := View{Chat: underTalk, Text: text, Cursor: len(text),
		Images: []input.Placed{opening(placed(text, "[imagen 1]", picture(1280, 720, "")))}}
	got, s := draw(v)
	mustContain(t, got, "  [imagen 1]  1280 x 720   Ctrl+G la abre · Retroceso la saca\n\n  [imagen 1]\n",
		"Enter envía    Ctrl+V pega texto o imagen    @ archivo")
	if !gold(s, "1280", "[imagen 1]") {
		t.Errorf("the tag of the row is not gold:\n%s", got)
	}

	// several: the one Ctrl+G opens says so, and only behind its tag it says it is taken out
	text = "[imagen 1][imagen 2] mirá [imagen 3] así"
	v = View{Chat: underTalk, Text: text, Cursor: len("[imagen 1]"), Images: []input.Placed{
		placed(text, "[imagen 1]", picture(1280, 720, "")),
		opening(placed(text, "[imagen 2]", picture(640, 480, "docs/envio.png"))),
	}}
	got, s = draw(v)
	mustContain(t, got, "[imagen 1]  1280 x 720\n", "[imagen 2]  640 x 480  docs/envio.png   Ctrl+G la abre\n")
	if strings.Contains(got, "Retroceso") {
		t.Errorf("backspace takes out the other one:\n%s", got)
	}
	// what only looks like a tag is not painted
	if !gold(s, "mirá", "[imagen 2]") || gold(s, "mirá", "[imagen 3]") || gold(s, "mirá", "así") {
		t.Errorf("gold is not only on the true tags:\n%s", got)
	}
	// with the cursor away from all, the last one
	v.Cursor = len(text)
	got, _ = draw(v)
	mustContain(t, got, "docs/envio.png   Ctrl+G la abre\n")

	// shrunk: the size it had, in both languages
	big := picture(2000, 1125, "")
	big.WasWidth, big.WasHeight = 5120, 2880
	text = "[imagen 1] x"
	v = View{Chat: underTalk, Text: text, Cursor: len(text), Images: []input.Placed{opening(placed(text, "[imagen 1]", big))}}
	got, _ = draw(v)
	mustContain(t, got, "2000 x 1125  era 5120 x 2880   Ctrl+G la abre")
	text = "[image 1] x"
	v.Words, v.Text, v.Cursor = words.New("en"), text, len(text)
	v.Images = []input.Placed{opening(placed(text, "[image 1]", big))}
	got, _ = draw(v)
	mustContain(t, got, "[image 1]  2000 x 1125  was 5120 x 2880   Ctrl+G opens it",
		"Enter sends    Ctrl+V pastes text or image    @ file")
	v.Cursor = len("[image 1]")
	got, _ = draw(v)
	mustContain(t, got, "Ctrl+G opens it · Backspace removes it")

	// at the start, the same keys
	text = "[imagen 1]"
	one := []input.Placed{placed(text, "[imagen 1]", picture(1280, 720, ""))}
	home := startView()
	home.Words, home.Recents.Marked, home.Text, home.Cursor, home.Images = es, 0, text, len(text), one
	home.Width = 100
	got, _ = draw(home)
	mustContain(t, got, "1280 x 720", "Ctrl+V pega texto o imagen")

	// without colors it is read all the same
	v = View{Chat: underTalk, Text: text, Cursor: len(text), Images: one}
	noColor = true
	got, _ = draw(v)
	mustContain(t, got, "[imagen 1]  1280 x 720", "> [imagen 1]")

	// narrow: what does not fit goes, the number and the size stay
	noColor, v.Width = false, 30
	got, _ = draw(v)
	mustContain(t, got, "[imagen 1]  1280 x 720\n")

	// low: all in one row
	text = "[imagen 1][imagen 2]"
	v = View{Chat: underTalk, Text: text, Cursor: len(text), Height: 8, Images: []input.Placed{
		placed(text, "[imagen 1]", picture(1280, 720, "")), placed(text, "[imagen 2]", picture(640, 480, ""))}}
	got, _ = draw(v)
	mustContain(t, got, "[imagen 1]  1280 x 720   [imagen 2]  640 x 480")

	// sent, and on its way: under its text, together if they fit
	pictures := []chat.Picture{{Width: 1280, Height: 720}, {Name: "docs/envio.png", Width: 640, Height: 480}}
	said := "[imagen 1][imagen 2] compará"
	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: said, Images: pictures},
		chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	together := "▌  [imagen 1]  1280 x 720     [imagen 2]  640 x 480  docs/envio.png"
	got, s = draw(View{Chat: c})
	mustContain(t, got, "compará", together)
	if !gold(s, "docs/envio.png", "[imagen 2]") {
		t.Errorf("the tag of the sent one is not gold:\n%s", got)
	}
	got, _ = draw(View{Chat: c, Width: 45})
	mustContain(t, got, "▌  [imagen 1]  1280 x 720", "▌  [imagen 2]  640 x 480  docs/envio.png")
	got, _ = draw(View{Chat: chat.Chat{Items: underway}, Sent: Sending{Text: said, Images: pictures, At: time.Now()}})
	mustContain(t, got, together)
}

// TestImagesConsole: the only key that pastes in that terminal is named, a tag is
// never cut in a narrow box, and what is said over the box at the start begins
// where its frame does.
func TestImagesConsole(t *testing.T) {
	draw := func(v View) (string, *screen) {
		t.Helper()
		v.Words = es
		s := newScreen(t, v.Width, v.Height)
		s.write((&Painter{Words: es}).Paint(v))
		return s.text(), s
	}
	underTalk := chat.Chat{Items: underway}
	boxed := func(text string, width int, keeps bool) View {
		image := placed(text, "[imagen 1]", picture(1280, 720, ""))
		image.CtrlVTaken = keeps
		return View{Chat: underTalk, Text: text, Cursor: len(text), Width: width, Height: 30, Images: []input.Placed{image}}
	}

	// the key, over a conversation and at the start
	home := startView()
	home.Words, home.Recents.Marked, home.Width, home.Height = es, 0, 100, 30
	for _, keeps := range []bool{false, true} {
		v := boxed("[imagen 1]", 90, keeps)
		home.Text, home.Cursor, home.Images = v.Text, v.Cursor, v.Images
		want, other := "Ctrl+V pega", "Alt+V"
		if keeps {
			want, other = "Alt+V pega", "Ctrl+V"
		}
		for _, v := range []View{v, home} {
			got, _ := draw(v)
			mustContain(t, got, want)
			if strings.Contains(got, other) {
				t.Errorf("keeps Ctrl+V %v: %s is named:\n%s", keeps, other, got)
			}
		}
	}

	// a narrow box: the tag goes down whole, and the cursor behind it
	for _, text := range []string{"mirá esto [imagen 1]", "miráestoya[imagen 1]"} {
		got, s := draw(boxed(text, 24, false))
		at := -1
		for y, row := range strings.Split(s.Text(), "\n") {
			if strings.Contains(row, "│  [imagen 1]") && !strings.Contains(row, "1280") {
				at = y
			}
		}
		if at < 0 {
			t.Errorf("%q: the tag is cut:\n%s", text, got)
			continue
		}
		if y, x := s.Cursor(); y != at || x != len("123[imagen 1]") {
			t.Errorf("%q: cursor at %d,%d, tag on row %d:\n%s", text, y, x, at, got)
		}
	}

	// at the start the notice begins where the frame does
	home = startView()
	home.Words, home.Recents.Marked, home.Width, home.Height = es, 0, 150, 40
	home.Hint = "Uno no ve imágenes"
	got, s := draw(home)
	column := func(text string) int {
		for _, row := range strings.Split(s.Text(), "\n") {
			if i := strings.Index(row, text); i >= 0 {
				return Width(row[:i])
			}
		}
		return -1
	}
	if frame, said := column("╭"), column(home.Hint); frame <= 0 || said != frame {
		t.Errorf("notice at %d, frame at %d:\n%s", said, frame, got)
	}
}
