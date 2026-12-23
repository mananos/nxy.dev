package input

import "testing"

// run feeds keys and returns what was sent.
func run(b *Box, keys ...[]Key) []string {
	var sent []string
	for _, ks := range keys {
		for _, key := range ks {
			if s, ok := b.Handle(key); ok {
				sent = append(sent, s)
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
	b.Restore([]string{"primero", "segundo"})
	if got := shown(&b); got != "primero\nsegundo\nborrador|" {
		t.Fatalf("restore: %q", got)
	}
	b = Box{}
	b.Restore(nil)
	b.Restore([]string{"solo"})
	if got := shown(&b); got != "solo|" {
		t.Fatalf("restore into empty: %q", got)
	}
}
