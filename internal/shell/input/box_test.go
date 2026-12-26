package input

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// run feeds keys and returns what was sent.
func run(b *Box, keys ...[]Key) []string {
	var sent []string
	for _, ks := range keys {
		for _, key := range ks {
			if d, ok := b.Handle(key); ok {
				sent = append(sent, d.Text)
			}
		}
	}
	return sent
}

// shown is the text with a bar at the cursor.
func shown(b *Box) string { return b.Text()[:b.Cursor()] + "|" + b.Text()[b.Cursor():] }

func TestBox(t *testing.T) {
	cases := []struct {
		name string
		keys [][]Key
		want string
	}{
		{"typing", [][]Key{r("año")}, "año|"},
		{"insert in the middle", [][]Key{r("ao"), k(Left), r("ñ")}, "añ|o"},
		{"backspace over an emoji with joiner", [][]Key{r("a👩‍💻"), k(Backspace)}, "a|"},
		{"backspace over a flag keeps the other", [][]Key{r("🇦🇷🇺🇾"), k(Backspace)}, "🇦🇷|"},
		{"left over a decomposed accent", [][]Key{r("e\u0301x"), k(Left, Left)}, "|e\u0301x"},
		{"delete a skin toned emoji", [][]Key{r("👍🏽!"), k(Home, Delete)}, "|!"},
		{"new line", [][]Key{r("uno"), k(NewLine), r("dos")}, "uno\ndos|"},
		{"backslash before enter", [][]Key{r("uno\\"), k(Enter), r("dos")}, "uno\ndos|"},
		{"paste", [][]Key{r("a "), paste("uno\ndos")}, "a uno\ndos|"},
		{"home and end stay in the line", [][]Key{paste("uno\ndos\ntres"), k(Up, Home), r(">"), k(End), r("<")}, "uno\n>dos<|\ntres"},
		{"up and down keep the column", [][]Key{paste("larga\nñ\notra"), k(Up, Up)}, "larg|a\nñ\notra"},
		{"down returns", [][]Key{paste("larga\nñ\notra"), k(Up, Up, Down, Down)}, "larga\nñ\notra|"},
		{"words", [][]Key{r("uno dos  tres"), k(WordLeft, WordLeft)}, "uno |dos  tres"},
		{"word right", [][]Key{r("uno dos"), k(Home, WordRight)}, "uno| dos"},
		{"word backspace", [][]Key{r("ver canción  "), k(WordBackspace)}, "ver |"},
		{"word backspace stops at punctuation", [][]Key{r("a/bc"), k(WordBackspace)}, "a/|"},
		{"word delete", [][]Key{r("uno dos"), k(Home, WordDelete)}, "| dos"},
		{"kill to the ends of the line", [][]Key{paste("uno\ndos tres"), k(Left, Left, Left, Left, KillToEnd)}, "uno\ndos |"},
		{"kill to start", [][]Key{paste("uno\ndos"), k(KillToStart)}, "uno\n|"},
		{"kill at the end of a line joins", [][]Key{paste("uno\ndos"), k(Up, KillToEnd)}, "uno|dos"},
		{"keys the loop owns change nothing", [][]Key{r("a"), k(Esc, CtrlC, CtrlD, Tab)}, "a|"},
		{"limits", [][]Key{k(Backspace, Delete, Left, Right, Up, Down, WordBackspace, WordDelete)}, "|"},
	}
	for _, c := range cases {
		var b Box
		if sent := run(&b, c.keys...); len(sent) != 0 {
			t.Errorf("%s: sent %q", c.name, sent)
		}
		if got := shown(&b); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	var b Box
	if sent := run(&b, r("  "), k(Enter, NewLine, Enter)); len(sent) != 0 {
		t.Fatalf("blank is not sent: %q", sent)
	}
	b = Box{}
	sent := run(&b, r("uno"), k(Enter), paste("dos\ntres"), k(Enter), r("a\\b"), k(Left, Left, Enter))
	want := []string{"uno", "dos\ntres", "a\\b"}
	if len(sent) != 3 || sent[0] != want[0] || sent[1] != want[1] || sent[2] != want[2] || b.Text() != "" {
		t.Fatalf("sent %q, left %q", sent, b.Text())
	}

	// history: the draft survives going up and down
	step := func(name string, key Kind, want string) {
		t.Helper()
		run(&b, k(key))
		if got := shown(&b); got != want {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
	}
	run(&b, r("borrador"))
	step("last sent", Up, "a\\b|")
	step("previous", Up, "dos\ntres|")
	step("inside a recalled entry", Up, "dos|\ntres")
	step("older", Up, "uno|")
	step("oldest stays", Up, "uno|")
	step("forward", Down, "dos\ntres|")
	step("forward again", Down, "a\\b|")
	step("draft", Down, "borrador|")

	// what was queued comes back before what is being written
	b.Restore([]Draft{{Text: "primero"}, {Text: "segundo"}})
	if got := shown(&b); got != "primero\nsegundo\nborrador|" {
		t.Fatalf("restore: %q", got)
	}
	b = Box{}
	b.Restore(nil)
	b.Restore([]Draft{{Text: "solo"}})
	if got := shown(&b); got != "solo|" {
		t.Fatalf("restore into empty: %q", got)
	}
}

func TestBoxUndo(t *testing.T) {
	var b Box
	step := func(name string, keys []Key, want string) {
		t.Helper()
		run(&b, keys)
		if got := shown(&b); got != want {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
	}
	step("typed", r("uno dos"), "uno dos|")
	step("a word", k(Undo), "uno |")
	step("the other", k(Undo), "|")
	step("nothing left", k(Undo), "|")
	step("a paste", paste("tres\ncuatro"), "tres\ncuatro|")
	step("erased in a row", k(Backspace, Backspace, Backspace), "tres\ncua|")
	step("back at once", k(Undo), "tres\ncuatro|")
	step("the paste", k(Undo), "|")
	step("a kill", append(r("abc"), k(Home, KillToEnd, Undo)...), "|abc")

	d := Decoder{}
	if got := d.Feed([]byte{0x1a, 0x1f}); len(got) != 2 || got[0].Kind != Undo || got[1].Kind != Undo {
		t.Fatalf("Ctrl+Z and Ctrl+_: %v", got)
	}

	b = Box{}
	run(&b, r("enviado"), k(Enter))
	step("what was sent does not come back", k(Undo), "|")
}

func TestBoxWords(t *testing.T) {
	cut := func(s string, width int) (out []string) {
		for _, l := range Lay(s, width) {
			out = append(out, s[l.Start:l.End])
		}
		return out
	}
	for _, c := range []struct {
		in    string
		width int
		want  []string
	}{
		{"uno dos tres cuatro", 10, []string{"uno dos ", "tres ", "cuatro"}},
		{"abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
		{"ab\n\ncd", 10, []string{"ab", "", "cd"}},
		{"abcd efgh", 4, []string{"abcd ", "efgh"}},
		{"una\tdos", 8, []string{"una\t", "dos"}},
		{"sin ancho no corta", 0, []string{"sin ancho no corta"}},
		{"", 10, []string{""}},
	} {
		if got := cut(c.in, c.width); !slices.Equal(got, c.want) {
			t.Errorf("%q in %d: got %q, want %q", c.in, c.width, got, c.want)
		}
	}

	b := Box{Width: 10}
	run(&b, paste("uno dos tres cuatro"))
	step := func(name string, key Kind, want string) {
		t.Helper()
		run(&b, k(key))
		if got := shown(&b); got != want {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
	}
	step("up a row seen", Up, "uno dos tres| cuatro")
	step("to the first", Up, "uno do|s tres cuatro")
	step("down", Down, "uno dos tres| cuatro")
	step("down to the last", Down, "uno dos tres cuatro|")
}

func TestBoxPaste(t *testing.T) {
	label := func(lines, letters int) string { return fmt.Sprintf("[%d/%d]", lines, letters) }
	shownAs := func(b *Box) string {
		s, at := b.Shown()
		return s[:at] + "|" + s[at:]
	}
	big := strings.Repeat("x\n", 10) + "x"
	long := strings.Repeat("y", 1001)

	b := Box{Label: label}
	run(&b, r("a "), paste(big), r(" b"))
	if got := shownAs(&b); got != "a [11/21] b|" {
		t.Fatalf("shown %q", got)
	}
	if b.Text() != "a "+big+" b" || b.Cursor() != len(b.Text()) {
		t.Fatalf("held %q at %d", b.Text(), b.Cursor())
	}
	run(&b, k(Left, Left, Backspace))
	if got := shownAs(&b); got != "a | b" || b.Text() != "a  b" {
		t.Fatalf("not erased whole: %q", got)
	}
	run(&b, k(Undo))
	if b.Text() != "a "+big+" b" {
		t.Fatalf("undone: %q", b.Text())
	}
	sent := run(&b, k(End, Enter))
	if len(sent) != 1 || sent[0] != "a "+big+" b" {
		t.Fatalf("sent %q", sent)
	}
	run(&b, k(Up))
	if got := shownAs(&b); got != "a [11/21] b|" {
		t.Fatalf("recalled %q", got)
	}

	b = Box{Label: label}
	run(&b, paste(long))
	if got := shownAs(&b); got != "[1/1001]|" {
		t.Fatalf("long %q", got)
	}
	b = Box{Label: label}
	small := strings.Repeat("z\n", 9) + "z"
	run(&b, paste(small))
	if got := shownAs(&b); got != small+"|" {
		t.Fatalf("ten lines are seen: %q", got)
	}
	// given back, it is summed up again
	b = Box{Label: label}
	run(&b, paste(big), k(Enter))
	b.Restore([]Draft{{Text: big}})
	if got := shownAs(&b); got != "[11/21]|" || b.Text() != big {
		t.Fatalf("restored %q", got)
	}
}

func TestHistory(t *testing.T) {
	up, down := k(Up), k(Down)
	step := func(b *Box, name string, keys []Key, want string) {
		t.Helper()
		run(b, keys)
		if got := b.Text(); got != want {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
	}

	// those of before go behind the new ones, without repeating them
	var b Box
	run(&b, r("nueva"), k(Enter), r("borrador"))
	b.Remember([]string{"vieja", "nueva", "otra"})
	step(&b, "new", up, "nueva")
	step(&b, "older", up, "otra")
	step(&b, "oldest", up, "vieja")
	step(&b, "nothing else", up, "vieja")
	step(&b, "forward", down, "otra")
	step(&b, "forward again", down, "nueva")
	step(&b, "draft", down, "borrador")

	// one sent again is kept once, as the last one
	b = Box{}
	run(&b, r("uno"), k(Enter), r("dos"), k(Enter), r("uno"), k(Enter))
	step(&b, "again", up, "uno")
	step(&b, "the other", up, "dos")
	step(&b, "no repeat", up, "dos")

	// those that arrive while going back do not move what is shown
	b = Box{}
	run(&b, r("nueva"), k(Enter), r("borrador"), up)
	b.Remember([]string{"vieja"})
	step(&b, "older once loaded", up, "vieja")
	step(&b, "back", down, "nueva")
	step(&b, "draft once loaded", down, "borrador")

	// only the last 100
	b = Box{}
	var many []string
	for i := range 150 {
		many = append(many, fmt.Sprint("m", i))
	}
	b.Remember(many)
	run(&b, r("x"), k(Enter))
	for range 200 {
		run(&b, up)
	}
	if got := b.Text(); got != "m51" {
		t.Fatalf("oldest of 100 = %q", got)
	}
}
