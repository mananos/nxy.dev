package input

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestBoxImage(t *testing.T) {
	tag := func(n int) string { return fmt.Sprintf("[imagen %d]", n) }
	box := func() *Box { return &Box{ImageTag: tag} }
	img := func(name string) chat.Image {
		return chat.Image{Picture: chat.Picture{Name: name, Width: 2, Height: 1}, Data: []byte(name)}
	}
	names := func(all []Placed) (out []string) {
		for _, p := range all {
			out = append(out, p.Name)
		}
		return out
	}
	is := func(b *Box, step, want string, images ...string) {
		t.Helper()
		if got := shown(b); got != want {
			t.Fatalf("%s: got %q, want %q", step, got, want)
		}
		if got, _ := b.Images(); !slices.Equal(names(got), images) {
			t.Fatalf("%s: images %q, want %q", step, names(got), images)
		}
	}
	// two is a box with "a[imagen 1]b[imagen 2]", the cursor at the end
	two := func() *Box {
		b := box()
		run(b, r("a"))
		b.Attach(img("uno"), false)
		run(b, r("b"))
		b.Attach(img("dos"), false)
		return b
	}

	b := two()
	is(b, "attached", "a[imagen 1]b[imagen 2]|", "uno", "dos")
	run(b, k(Left))
	is(b, "skipped as a letter", "a[imagen 1]b|[imagen 2]", "uno", "dos")
	run(b, k(Left, Left))
	is(b, "skipped again", "a|[imagen 1]b[imagen 2]", "uno", "dos")
	run(b, k(Right))
	is(b, "forward", "a[imagen 1]|b[imagen 2]", "uno", "dos")
	run(b, k(Backspace))
	is(b, "erased from behind, renumbered", "a|b[imagen 1]", "dos")
	run(b, k(Undo))
	is(b, "back", "a[imagen 1]|b[imagen 2]", "uno", "dos")
	run(b, k(Left, Delete))
	is(b, "erased from ahead", "a|b[imagen 1]", "dos")
	run(b, k(Undo, End, WordBackspace))
	is(b, "a word of its own", "a[imagen 1]b|", "uno")
	run(b, k(WordLeft, WordLeft))
	is(b, "by word", "a|[imagen 1]b", "uno")
	run(b, k(WordDelete))
	is(b, "word delete", "a|b")

	// one put before the others takes its number
	b = two()
	run(b, k(Home))
	b.Attach(img("cero"), false)
	is(b, "first", "[imagen 1]|a[imagen 2]b[imagen 3]", "cero", "uno", "dos")

	// where each is seen and which one the cursor touches
	b = two()
	images, touched := b.Images()
	s, _ := b.Shown()
	for i, p := range images {
		if s[p.At:p.End] != tag(i+1) {
			t.Fatalf("place %d: %q", i, s[p.At:p.End])
		}
	}
	if touched != 1 {
		t.Fatalf("after the last: %d", touched)
	}
	run(b, k(Left, Left))
	if _, touched = b.Images(); touched != 0 {
		t.Fatalf("after the first: %d", touched)
	}
	run(b, k(Home))
	if _, touched = b.Images(); touched != -1 {
		t.Fatalf("away: %d", touched)
	}
	run(b, k(Right))
	if _, touched = b.Images(); touched != 0 {
		t.Fatalf("before the first: %d", touched)
	}

	// a tag written or pasted by hand is text
	b = box()
	run(b, r("[imagen 1] "), paste("[imagen 1]"))
	b.Attach(img("uno"), false)
	is(b, "look alike", "[imagen 1] [imagen 1][imagen 1]|", "uno")
	run(b, k(Home, Delete))
	is(b, "erased by letters", "|imagen 1] [imagen 1][imagen 1]", "uno")

	// Ctrl+C empties all and Ctrl+Z brings it back
	b = two()
	if !b.Clear() {
		t.Fatal("not emptied")
	}
	is(b, "cleared", "|")
	run(b, k(Undo))
	is(b, "not cleared", "a[imagen 1]b[imagen 2]|", "uno", "dos")

	// a mention behind a tag, which the image takes the place of
	b = box()
	b.Attach(img("uno"), false)
	run(b, r("@fo"))
	if q, ok := b.Mention(); !ok || q != "fo" {
		t.Fatalf("mention %q %v", q, ok)
	}
	b.Attach(img("dos"), true)
	is(b, "over the mention", "[imagen 1][imagen 2] |", "uno", "dos")

	// sent, and back with the arrow
	b = two()
	var sent []Draft
	for _, key := range k(Enter) {
		if d, ok := b.Handle(key); ok {
			sent = append(sent, d)
		}
	}
	if len(sent) != 1 || sent[0].Text != "a[imagen 1]b[imagen 2]" || !slices.Equal(names(sent[0].Images), []string{"uno", "dos"}) {
		t.Fatalf("sent %+v", sent)
	}
	for i, p := range sent[0].Images {
		if sent[0].Text[p.At:p.End] != tag(i+1) || string(p.Data) != p.Name {
			t.Fatalf("sent image %d: %+v", i, p)
		}
	}
	is(b, "empty", "|")
	run(b, k(Undo))
	is(b, "what was sent does not come back", "|")
	run(b, k(Up))
	is(b, "recalled", "a[imagen 1]b[imagen 2]|", "uno", "dos")

	// only an image is a message
	b = box()
	b.Attach(img("uno"), false)
	if got := run1(b, Key{Kind: Enter}); got.Text != "[imagen 1]" || len(got.Images) != 1 {
		t.Fatalf("alone: %+v", got)
	}
	// the same text with another image is another message
	b.Attach(img("dos"), false)
	run1(b, Key{Kind: Enter})
	run(b, k(Up, Up))
	is(b, "both kept", "[imagen 1]|", "uno")

	// two messages come back ahead of what is written, renumbered
	b = two()
	first := run1(b, Key{Kind: Enter})
	b.Attach(img("tres"), false)
	second := run1(b, Key{Kind: Enter})
	run(b, r("[imagen 1] "))
	b.Attach(img("cuatro"), false)
	b.Restore([]Draft{first, second})
	is(b, "restored", "a[imagen 1]b[imagen 2]\n[imagen 3]\n[imagen 1] [imagen 4]|", "uno", "dos", "tres", "cuatro")

	// a big paste comes back summed up, with its image
	big := strings.Repeat("x\n", 10) + "x"
	b = box()
	run(b, paste(big))
	b.Attach(img("uno"), false)
	d := run1(b, Key{Kind: Enter})
	b.Restore([]Draft{d})
	s, _ = b.Shown()
	if s != "[…][imagen 1]" || b.Text() != big+"[imagen 1]" {
		t.Fatalf("folded %q", s)
	}

	// the messages before keep up to 64 MB of images
	b = box()
	run(b, r("sin imagen"))
	run1(b, Key{Kind: Enter})
	for _, name := range []string{"uno", "dos", "tres", "cuatro"} {
		run(b, r(name))
		heavy := img(name)
		heavy.Data = make([]byte, 20<<20)
		b.Attach(heavy, false)
		run1(b, Key{Kind: Enter})
	}
	var kept []string
	for range 10 {
		run(b, k(Up))
		if got := b.Text(); !slices.Contains(kept, got) {
			kept = append(kept, got)
		}
	}
	if want := []string{"cuatro[imagen 1]", "tres[imagen 1]", "dos[imagen 1]", "sin imagen"}; !slices.Equal(kept, want) {
		t.Fatalf("kept %q", kept)
	}

	// a dropped path: undone gives the path as it came, and again takes it out,
	// whether it was pasted or came as keys
	const path = `"c:\mis fotos\una foto.png"`
	for name, drop := range map[string]func(b *Box){
		"pasted": func(b *Box) { b.Drop(path, []chat.Image{img("uno")}) },
		"keys": func(b *Box) {
			for _, c := range path {
				run(b, r(string(c)))
			}
			if !b.Swap(path, []chat.Image{img("uno")}) {
				t.Fatal("not swapped")
			}
		},
	} {
		b = box()
		run(b, r("ver "))
		drop(b)
		is(b, name, "ver [imagen 1]|", "uno")
		run(b, k(Undo))
		is(b, name+": the path back", "ver "+path+"|")
		run(b, k(Undo))
		is(b, name+": the path out", "ver |")
	}
}

// run1 feeds a key that sends, and returns what was sent.
func run1(b *Box, key Key) Draft {
	d, _ := b.Handle(key)
	return d
}

// TestLayWhole: a whole stretch, as the tag of an image, is not cut: it goes
// down as one, unless it is wider than a row.
func TestLayWhole(t *testing.T) {
	for _, c := range []struct {
		text  string
		width int
		want  []string
	}{
		{"mira esto [imagen 1]", 19, []string{"mira esto ", "[imagen 1]"}},
		{"miraestoya[imagen 1]", 19, []string{"miraestoya", "[imagen 1]"}},
		{"ab [imagen 1]cd", 13, []string{"ab [imagen 1]", "cd"}},
		{"ab [imagen 1]", 10, []string{"ab ", "[imagen 1]"}},
		{"[imagen 1]", 7, []string{"[imagen ", "1]"}},
	} {
		at := strings.Index(c.text, "[")
		var got []string
		for _, l := range Lay(c.text, c.width, Line{at, at + len("[imagen 1]")}) {
			got = append(got, c.text[l.Start:l.End])
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q in %d: %q, want %q", c.text, c.width, got, c.want)
		}
	}
}
