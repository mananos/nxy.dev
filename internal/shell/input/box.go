package input

import (
	"slices"
	"strings"
	"unicode"
)

// Box is the message being written. The zero value is an empty box.
//
// The cursor moves by what is seen as one character (an accent or an emoji made
// of several runes counts once), and lines are those of the text: the box does
// not know how wide the terminal is.
type Box struct {
	text   []rune
	cursor int
	goal   int // column kept while moving up and down
	moving bool

	history []string
	back    int    // how many entries back is shown, 0 for the draft
	draft   string // what was being written before going back
}

// Text is what the box holds.
func (b *Box) Text() string { return string(b.text) }

// Cursor is the byte of Text the cursor is before.
func (b *Box) Cursor() int { return len(string(b.text[:b.cursor])) }

// Restore puts messages that were queued back, ahead of what is being written.
func (b *Box) Restore(queued []string) {
	if len(queued) == 0 {
		return
	}
	s := strings.Join(queued, "\n")
	if len(b.text) > 0 {
		s += "\n" + b.Text()
	}
	b.set(s)
	b.back, b.moving = 0, false
}

// Handle applies a key. It returns the message and true when the key sends it.
// Keys that belong to whoever runs the box (Esc, Tab, Ctrl+C, Ctrl+D) do nothing.
func (b *Box) Handle(k Key) (string, bool) {
	moving := b.moving
	b.moving = false
	switch k.Kind {
	case Rune, Paste:
		b.insert(k.Text)
	case NewLine:
		b.insert("\n")
	case Enter:
		return b.enter()
	case Backspace:
		b.remove(b.prev(b.cursor), b.cursor)
	case Delete:
		b.remove(b.cursor, b.next(b.cursor))
	case WordBackspace:
		b.remove(b.wordLeft(), b.cursor)
	case WordDelete:
		b.remove(b.cursor, b.wordRight())
	case Left:
		b.cursor = b.prev(b.cursor)
	case Right:
		b.cursor = b.next(b.cursor)
	case WordLeft:
		b.cursor = b.wordLeft()
	case WordRight:
		b.cursor = b.wordRight()
	case Home:
		b.cursor = b.lineStart(b.cursor)
	case End:
		b.cursor = b.lineEnd(b.cursor)
	case KillToStart:
		b.remove(b.lineStart(b.cursor), b.cursor)
	case KillToEnd:
		end := b.lineEnd(b.cursor)
		if end == b.cursor && end < len(b.text) {
			end++ // at the end of a line, join the next one
		}
		b.remove(b.cursor, end)
	case Up, Down:
		b.moving = moving
		b.vertical(k.Kind)
	}
	return "", false
}

func (b *Box) enter() (string, bool) {
	// a backslash at the end of a line asks for a new one, for terminals that
	// send neither Ctrl+J nor Alt+Enter
	if c := b.cursor; c > 0 && b.text[c-1] == '\\' && c == b.lineEnd(c) {
		b.text[c-1] = '\n'
		b.back = 0
		return "", false
	}
	s := b.Text()
	if strings.TrimSpace(s) == "" {
		return "", false
	}
	if len(b.history) == 0 || b.history[len(b.history)-1] != s {
		b.history = append(b.history, s)
	}
	b.set("")
	b.back = 0
	return s, true
}

func (b *Box) set(s string) {
	b.text = []rune(s)
	b.cursor = len(b.text)
}

func (b *Box) insert(s string) {
	r := []rune(s)
	b.text = slices.Insert(b.text, b.cursor, r...)
	b.cursor += len(r)
	b.back = 0 // an edited entry is the new draft
}

func (b *Box) remove(from, to int) {
	if from == to {
		return
	}
	b.text = slices.Delete(b.text, from, to)
	b.cursor = from
	b.back = 0
}

// vertical moves a line up or down and, past the first or last, through history.
func (b *Box) vertical(kind Kind) {
	start := b.lineStart(b.cursor)
	var to int
	switch {
	case kind == Up && start > 0:
		to = b.lineStart(start - 1)
	case kind == Down && b.lineEnd(b.cursor) < len(b.text):
		to = b.lineEnd(b.cursor) + 1
	default:
		b.recall(kind)
		return
	}
	if !b.moving {
		b.goal = 0
		for i := start; i < b.cursor; i = b.next(i) {
			b.goal++
		}
		b.moving = true
	}
	end := b.lineEnd(to)
	for n := 0; n < b.goal && to < end; n++ {
		to = b.next(to)
	}
	b.cursor = to
}

func (b *Box) recall(kind Kind) {
	b.moving = false
	switch {
	case kind == Up && b.back < len(b.history):
		if b.back == 0 {
			b.draft = b.Text()
		}
		b.back++
	case kind == Down && b.back > 0:
		b.back--
	default:
		return
	}
	if b.back == 0 {
		b.set(b.draft)
		return
	}
	b.set(b.history[len(b.history)-b.back])
}

func (b *Box) lineStart(i int) int {
	for i > 0 && b.text[i-1] != '\n' {
		i--
	}
	return i
}

func (b *Box) lineEnd(i int) int {
	for i < len(b.text) && b.text[i] != '\n' {
		i++
	}
	return i
}

// prev and next are the character boundaries around i.
func (b *Box) prev(i int) int {
	for i > 0 {
		i--
		if b.boundary(i) {
			break
		}
	}
	return i
}

func (b *Box) next(i int) int {
	for i < len(b.text) {
		i++
		if b.boundary(i) {
			break
		}
	}
	return i
}

const joiner = '\u200d'

// boundary reports whether a character starts at i. It covers accents, emoji
// with joiners, skin tones, tags and flags, not the whole of Unicode UAX 29.
func (b *Box) boundary(i int) bool {
	if i <= 0 || i >= len(b.text) {
		return true
	}
	r, before := b.text[i], b.text[i-1]
	switch {
	case r == '\n' || before == '\n':
		return true
	case unicode.Is(unicode.M, r), r == joiner, before == joiner:
		return false
	case r >= 0x1f3fb && r <= 0x1f3ff, r >= 0xe0020 && r <= 0xe007f:
		return false
	case regional(r) && regional(before): // flags go in pairs
		n := 0
		for j := i - 1; j >= 0 && regional(b.text[j]); j-- {
			n++
		}
		return n%2 == 0
	}
	return true
}

func regional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

// class tells spaces, words and the rest apart, by the first rune of a character.
func (b *Box) class(i int) int {
	switch r := b.text[i]; {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r), unicode.IsDigit(r), r == '_':
		return 1
	}
	return 2
}

func (b *Box) wordLeft() int {
	i := b.cursor
	for i > 0 && b.class(b.prev(i)) == 0 {
		i = b.prev(i)
	}
	if i == 0 {
		return 0
	}
	for c := b.class(b.prev(i)); i > 0 && b.class(b.prev(i)) == c; {
		i = b.prev(i)
	}
	return i
}

func (b *Box) wordRight() int {
	i := b.cursor
	for i < len(b.text) && b.class(i) == 0 {
		i = b.next(i)
	}
	if i == len(b.text) {
		return i
	}
	for c := b.class(i); i < len(b.text) && b.class(i) == c; {
		i = b.next(i)
	}
	return i
}
