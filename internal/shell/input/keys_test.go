package input

import (
	"slices"
	"testing"
)

func r(s string) []Key {
	var out []Key
	for _, c := range s {
		out = append(out, Key{Kind: Rune, Text: string(c)})
	}
	return out
}

func k(kinds ...Kind) []Key {
	var out []Key
	for _, kind := range kinds {
		out = append(out, Key{Kind: kind})
	}
	return out
}

func paste(s string) []Key { return []Key{{Kind: Paste, Text: s}} }

func at(kind Kind, col, row int) Key { return Key{Kind: kind, Col: col, Row: row} }

func decode(chunks ...[]byte) []Key {
	var d Decoder
	var out []Key
	for _, c := range chunks {
		out = append(out, d.Feed(c)...)
	}
	return append(out, d.Flush()...)
}

func TestKeys(t *testing.T) {
	cases := []struct {
		name, in string
		want     []Key
	}{
		{"text with accents and emoji", "añ€🚀", r("añ€🚀")},
		{"enter", "\r", k(Enter)},
		{"ctrl+j is a new line", "\n", k(NewLine)},
		{"alt+enter is a new line", "\x1b\r", k(NewLine)},
		{"alt+ctrl+j is a new line", "\x1b\n", k(NewLine)},
		{"csi arrows", "\x1b[A\x1b[B\x1b[C\x1b[D", k(Up, Down, Right, Left)},
		{"application mode arrows", "\x1bOA\x1bOB\x1bOC\x1bOD", k(Up, Down, Right, Left)},
		{"windows terminal home, end, delete", "\x1b[H\x1b[F\x1b[3~", k(Home, End, Delete)},
		{"linux console and tmux home, end", "\x1b[1~\x1b[4~\x1b[7~\x1b[8~\x1bOH\x1bOF", k(Home, End, Home, End, Home, End)},
		{"ctrl and alt arrows move by word", "\x1b[1;5C\x1b[1;5D\x1b[1;3C\x1b[1;3D\x1bf\x1bb", k(WordRight, WordLeft, WordRight, WordLeft, WordRight, WordLeft)},
		{"ctrl and alt with up and down jump between messages", "\x1b[1;5A\x1b[1;5B\x1b[1;3A\x1b[1;3B", k(PrevMessage, NextMessage, PrevMessage, NextMessage)},
		{"ctrl+f searches", "\x06\x1b[102;5u", k(Find, Find)},
		{"backspace", "\x7f", k(Backspace)},
		{"ctrl+backspace, ctrl+w and alt+backspace", "\x08\x17\x1b\x7f\x1b\x08", k(WordBackspace, WordBackspace, WordBackspace, WordBackspace)},
		{"ctrl+delete and alt+d", "\x1b[3;5~\x1bd", k(WordDelete, WordDelete)},
		{"control letters", "\x01\x05\x02\x06\x10\x0e\x15\x0b\x03\x04\t", k(Home, End, Left, Find, Up, Down, KillToStart, KillToEnd, CtrlC, CtrlD, Tab)},
		{"lone escape", "\x1b", k(Esc)},
		{"two escapes", "\x1b\x1b", k(Esc, Esc)},
		{"escape then arrow", "\x1b\x1b[A", k(Esc, Up)},
		{"escape then ctrl+c", "\x1b\x03", k(Esc, CtrlC)},
		{"unknown sequences are ignored", "\x1b[15~\x1b[I\x1b[?1;2c\x1bOPa", r("a")},
		{"paste does not send", "\x1b[200~uno\r\ndos\rtres\n\ty\x1b[201~", paste("uno\ndos\ntres\n\ty")},
		{"paste drops controls and escape sequences", "\x1b[200~a\x1b[31mb\x03c\u009b\x1b[201~\r", append(paste("abc"), k(Enter)...)},
		{"paste keeps emoji", "\x1b[200~ñ 👩‍💻\x1b[201~", paste("ñ 👩‍💻")},
		{"invalid bytes are dropped", "a\xff\xc3b", r("ab")},
		{"page up and down", "\x1b[5~\x1b[6~\x1b[5;5~\x1b[6;2~", k(PageUp, PageDown, PageUp, PageDown)},
		{"ctrl+s", "\x13", k(CtrlS)},
		{"ctrl+g", "\x07\x1b[103;5u\x1b[27;5;103~", k(CtrlG, CtrlG, CtrlG)},
		{"ctrl+o and ctrl+t", "\x0f\x14\x1b[111;5u\x1b[27;5;116~", k(CtrlO, CtrlT, CtrlO, CtrlT)},
		{"wheel", "\x1b[<64;10;5M\x1b[<65;1;1M\x1b[<80;2;3M", []Key{at(WheelUp, 9, 4), at(WheelDown, 0, 0), at(WheelUp, 1, 2)}},
		{"press, drag and release", "\x1b[<0;3;2M\x1b[<32;300;120M\x1b[<0;300;120m", []Key{at(MousePress, 2, 1), at(MouseDrag, 299, 119), at(MouseRelease, 299, 119)}},
		{"other buttons and moves are ignored", "\x1b[<2;1;1m\x1b[<1;1;1m\x1b[<34;1;1M\x1b[<35;1;1M\x1b[<66;1;1M\x1b[<67;1;1M\x1b[<128;1;1Ma", r("a")},
		{"old mouse format", "\x1b[M !!a\x1b[M`\x7f\xffb\x1b[M#[Ac", r("abc")},
		{"broken old mouse format", "\x1b[M \x1b[A\x1b[M\r", k(Up, Enter)},
		{"broken mouse sequences", "\x1b[<M\x1b[<0;1M\x1b[<0;1;1;1M\x1b[<0;0;0M\x1b[<0;1;1~\x1b[<0;1\x1b[B\x1b[0;1;1Mz", append(k(Down), r("z")...)},
	}
	for _, c := range cases {
		in := []byte(c.in)
		if got := decode(in); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		// a read may end at any byte
		for i := 1; i < len(in); i++ {
			if got := decode(in[:i], in[i:]); !slices.Equal(got, c.want) {
				t.Errorf("%s cut at %d: got %+v, want %+v", c.name, i, got, c.want)
			}
		}
		var single [][]byte
		for i := range in {
			single = append(single, in[i:i+1])
		}
		if got := decode(single...); !slices.Equal(got, c.want) {
			t.Errorf("%s byte by byte: got %+v, want %+v", c.name, got, c.want)
		}
	}

	var d Decoder
	if got := d.Feed([]byte("\x1b")); len(got) != 0 || !d.Pending() {
		t.Fatalf("lone escape waits for the deadline: got %+v, pending %v", got, d.Pending())
	}
	if got := d.Flush(); !slices.Equal(got, k(Esc)) || d.Pending() {
		t.Fatalf("deadline: got %+v, pending %v", got, d.Pending())
	}
	// an unfinished sequence is dropped at the deadline
	d.Feed([]byte("\x1b[1;"))
	if got := d.Flush(); len(got) != 0 || d.Pending() {
		t.Fatalf("unfinished sequence: got %+v, pending %v", got, d.Pending())
	}
	// a mouse sequence that arrives slowly is never dropped half way, which
	// would leave the rest to be read as text
	for _, c := range []struct {
		first, rest string
		want        []Key
	}{
		{"\x1b[<0;1", ";1M", []Key{at(MousePress, 0, 0)}},
		{"\x1b[<", "64;1;1M", []Key{at(WheelUp, 0, 0)}},
		{"\x1b[M ", "!!", nil},
	} {
		got := d.Feed([]byte(c.first))
		got = append(got, d.Flush()...)
		if got = append(got, d.Feed([]byte(c.rest))...); !slices.Equal(got, c.want) {
			t.Fatalf("slow mouse %q %q: got %+v", c.first, c.rest, got)
		}
	}
	// half a letter and an open paste are not cut by the deadline
	d.Feed([]byte("\xc3"))
	if got := append(d.Flush(), d.Feed([]byte("\xb1"))...); d.Pending() || !slices.Equal(got, r("ñ")) {
		t.Fatalf("split letter: got %+v", got)
	}
	d.Feed([]byte("\x1b[200~a\x1b"))
	if got := d.Flush(); len(got) != 0 || d.Pending() {
		t.Fatalf("open paste: got %+v, pending %v", got, d.Pending())
	}
	if got := d.Feed([]byte("[201~")); !slices.Equal(got, paste("a")) {
		t.Fatalf("closed paste: got %+v", got)
	}
}

// Ctrl+V and the right and middle buttons are keys of their own, and a text from
// the clipboard is the key of a paste.
func TestPaste(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []Key
	}{
		{"\x16\x1b[118;5u\x1b[27;5;118~", k(PasteKey, PasteKey, PasteKey)},
		{"\x1bv\x1b[118;3u\x1b[27;3;118~", k(PasteKey, PasteKey, PasteKey)}, // Alt+V
		{"\x1b[<2;4;2M\x1b[<2;4;2m", []Key{at(RightPress, 3, 1)}},
		{"\x1b[<1;4;2M\x1b[<1;4;2m", []Key{at(MiddlePress, 3, 1)}},
		{"\x1b[200~a\x1b[31mb\x1b]0;t\x07c\x1b[201~", paste("abc")},
	} {
		if got := decode([]byte(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.in, got, c.want)
		}
	}
	if got, ok := Pasted("uno\r\ndos\rtres\x1b[0m\u202e\x00\xff"); !ok || got != paste("uno\ndos\ntres")[0] {
		t.Errorf("pasted: %+v, %v", got, ok)
	}
	for _, empty := range []string{"", "\x1b[0m\x03"} {
		if got, ok := Pasted(empty); ok {
			t.Errorf("%q: pasted %+v", empty, got)
		}
	}
}

// The keys with a modifier, as a terminal that was asked for them sends them:
// CSI code;modifier u, or CSI 27;modifier;code ~ of xterm.
func TestShiftEnter(t *testing.T) {
	cases := []struct {
		name, in string
		want     []Key
	}{
		{"shift+enter", "\x1b[13;2u\x1b[27;2;13~", k(NewLine, NewLine)},
		{"alt and ctrl+enter", "\x1b[13;3u\x1b[13;5u\x1b[27;5;13~", k(NewLine, NewLine, NewLine)},
		{"enter alone sends", "\r\x1b[13u\x1b[13;129u", k(Enter, Enter, Enter)},
		{"keypad enter", "\x1b[57414u\x1b[57414;2u", k(Enter, NewLine)},
		{"escape", "\x1b[27u\x1b[27;1:1u", k(Esc, Esc)},
		{"ctrl letters", "\x1b[99;5u\x1b[27;5;99~\x1b[100;5u\x1b[117;5u\x1b[106;5u", k(CtrlC, CtrlC, CtrlD, KillToStart, NewLine)},
		{"ctrl with caps and num lock", "\x1b[99;197u", k(CtrlC)},
		{"ctrl+shift letter", "\x1b[27;6;67~\x1b[122;6u", k(CtrlC, Undo)},
		{"ctrl+_", "\x1b[95;5u\x1b[45;6u\x1b[27;6;95~", k(Undo, Undo, Undo)},
		{"backspace", "\x1b[127;2u\x1b[127;5u\x1b[127;3u\x1b[27;5;8~", k(Backspace, WordBackspace, WordBackspace, WordBackspace)},
		{"tab", "\x1b[9u\x1b[9;2u\x1b[27;2;9~", k(Tab)},
		{"alt letters", "\x1b[98;3u\x1b[102;3u\x1b[100;3u\x1b[27;3;98~", k(WordLeft, WordRight, WordDelete, WordLeft)},
		{"shift alone writes", "\x1b[27;2;65~\x1b[97;2u\x1b[32;2u\x1b[27;2;63~", r("AA ?")},
		{"other modifiers do nothing", "\x1b[99;9u\x1b[97;7u\x1b[57441;2u\x1b[u", nil},
		{"a paste does not change", "\x1b[200~a\rb\x1b[201~\r", append(paste("a\nb"), k(Enter)...)},
	}
	for _, c := range cases {
		in := []byte(c.in)
		if got := decode(in); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		for i := 1; i < len(in); i++ {
			if got := decode(in[:i], in[i:]); !slices.Equal(got, c.want) {
				t.Errorf("%s cut at %d: got %+v, want %+v", c.name, i, got, c.want)
			}
		}
	}
}
