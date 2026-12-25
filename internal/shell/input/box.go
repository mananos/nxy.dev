package input

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Box is the message being written. The zero value is an empty box.
//
// The cursor moves by what is seen as one character (an accent or an emoji made
// of several runes counts once), and up and down go by the rows that are seen.
//
// A big paste is held as one character, negative so that nothing typed is taken
// for it: what is seen of it is its Label and what is sent is all of it.
type Box struct {
	// Width is the cells of a row of the box; 0 if rows are only those of the text.
	Width int
	// Label says what is seen of a big paste.
	Label func(lines, letters int) string

	text   []rune
	cursor int
	goal   int // column kept while moving up and down
	moving bool
	pastes []string // the big ones, by their character

	steps []step // to undo, the last one at the end
	run   edit   // of the last step, which the same one goes on

	history [][]rune
	back    int    // how many entries back is shown, 0 for the draft
	draft   []rune // what was being written before going back
}

// step is what the box held before a change.
type step struct {
	text   []rune
	cursor int
}

// edit is a kind of change: those in a row are undone at once.
type edit int

const (
	alone   edit = iota // never goes on
	typing              // the letters of a word
	erasing             // one character after another
)

// A paste with more than these is big.
const (
	bigLines   = 10
	bigLetters = 1000
)

// maxSteps is how many changes can be undone.
const maxSteps = 200

// Kept is how many messages before the box keeps.
const Kept = 100

// Text is what the box holds.
func (b *Box) Text() string { return b.expand(b.text) }

// Cursor is the byte of Text the cursor is before.
func (b *Box) Cursor() int { return len(b.expand(b.text[:b.cursor])) }

// Shown is what is seen of the box, with the big pastes summed up, and the byte
// of it the cursor is before.
func (b *Box) Shown() (string, int) {
	s, at := b.shown()
	return s, at[b.cursor]
}

// shown is what is seen and, for each character and for the end, its byte in it.
func (b *Box) shown() (string, []int) {
	var out strings.Builder
	at := make([]int, len(b.text)+1)
	for i, r := range b.text {
		at[i] = out.Len()
		if r >= 0 {
			out.WriteRune(r)
			continue
		}
		p := b.pasted(r)
		if b.Label == nil {
			out.WriteString("[…]")
		} else {
			out.WriteString(b.Label(lineCount(p), utf8.RuneCountInString(p)))
		}
	}
	at[len(b.text)] = out.Len()
	return out.String(), at
}

func lineCount(s string) int { return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1 }

func (b *Box) pasted(r rune) string { return b.pastes[-int(r)-1] }

// expand is text with the big pastes whole.
func (b *Box) expand(text []rune) string {
	var out strings.Builder
	for _, r := range text {
		if r >= 0 {
			out.WriteRune(r)
		} else {
			out.WriteString(b.pasted(r))
		}
	}
	return out.String()
}

// fold is s with what was pasted big held as one character again.
func (b *Box) fold(s string) []rune {
	out := []rune(s)
	for n, p := range b.pastes {
		whole := []rune(p)
		for i := 0; i+len(whole) <= len(out); i++ {
			if out[i] == whole[0] && slices.Equal(out[i:i+len(whole)], whole) {
				out = slices.Replace(out, i, i+len(whole), rune(-n-1))
			}
		}
	}
	return out
}

// Replace puts s in place of what is being written, as a completion does.
func (b *Box) Replace(s string) {
	b.save(alone)
	b.set([]rune(s))
	b.back, b.moving, b.run = 0, false, alone
}

// Mention is what follows an @ that starts a word, up to the cursor.
func (b *Box) Mention() (string, bool) {
	at := b.mentioned()
	if at < 0 {
		return "", false
	}
	return string(b.text[at+1 : b.cursor]), true
}

// mentioned is where the @ of the mention is, -1 if there is none.
func (b *Box) mentioned() int {
	i := b.cursor
	for i > 0 && b.text[i-1] >= 0 && !unicode.IsSpace(b.text[i-1]) {
		i--
	}
	if i == b.cursor || b.text[i] != '@' || i > 0 && b.text[i-1] < 0 {
		return -1
	}
	return i
}

// Name puts s, with a space behind, in place of the mention and its @.
func (b *Box) Name(s string) {
	at := b.mentioned()
	if at < 0 {
		return
	}
	b.save(alone)
	b.text = slices.Delete(b.text, at, b.cursor)
	b.cursor = at
	spaced := b.cursor < len(b.text) && unicode.IsSpace(b.text[b.cursor])
	if !spaced {
		s += " "
	}
	b.insert([]rune(s))
	if spaced {
		b.cursor++
	}
	b.moving, b.run = false, alone
}

// Restore puts messages that were queued back, ahead of what is being written.
func (b *Box) Restore(queued []string) {
	if len(queued) == 0 {
		return
	}
	s := b.fold(strings.Join(queued, "\n"))
	if len(b.text) > 0 {
		s = append(append(s, '\n'), b.text...)
	}
	b.save(alone)
	b.set(s)
	b.back, b.moving, b.run = 0, false, alone
}

// Clear empties the box, keeping what it held with the messages before. It
// reports whether it held anything.
func (b *Box) Clear() bool {
	if len(b.text) == 0 {
		return false
	}
	if strings.TrimSpace(b.Text()) != "" {
		b.remember()
	}
	b.save(alone)
	b.set(nil)
	b.back, b.moving, b.run = 0, false, alone
	return true
}

// Handle applies a key. It returns the message and true when the key sends it.
// Keys that belong to whoever runs the box (Esc, Tab, Ctrl+C, Ctrl+D) do nothing.
func (b *Box) Handle(k Key) (string, bool) {
	moving := b.moving
	b.moving = false
	switch k.Kind {
	case Rune, Backspace, Delete:
	default:
		b.run = alone
	}
	switch k.Kind {
	case Rune:
		b.write(k.Text)
	case Paste:
		b.save(alone)
		b.paste(k.Text)
	case NewLine:
		b.save(alone)
		b.insert([]rune("\n"))
	case Undo:
		b.undo()
	case Enter:
		return b.enter()
	case Backspace:
		b.remove(b.prev(b.cursor), b.cursor, erasing)
	case Delete:
		b.remove(b.cursor, b.next(b.cursor), erasing)
	case WordBackspace:
		b.remove(b.wordLeft(), b.cursor, alone)
	case WordDelete:
		b.remove(b.cursor, b.wordRight(), alone)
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
		b.remove(b.lineStart(b.cursor), b.cursor, alone)
	case KillToEnd:
		end := b.lineEnd(b.cursor)
		if end == b.cursor && end < len(b.text) {
			end++ // at the end of a line, join the next one
		}
		b.remove(b.cursor, end, alone)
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
		b.save(alone)
		b.text[c-1] = '\n'
		b.back = 0
		return "", false
	}
	s := b.Text()
	if strings.TrimSpace(s) == "" {
		return "", false
	}
	b.remember()
	b.set(nil)
	b.back, b.steps, b.run = 0, nil, alone
	return s, true
}

// remember adds what the box holds to the messages before, as the last one.
func (b *Box) remember() {
	s := b.Text()
	b.history = slices.DeleteFunc(b.history, func(h []rune) bool { return b.expand(h) == s })
	b.history = append(b.history, slices.Clone(b.text))
	if n := len(b.history) - Kept; n > 0 {
		b.history = slices.Delete(b.history, 0, n)
	}
}

// Remember adds messages sent before, the oldest first, behind those the box
// already has: it moves neither what is written nor the one gone back to.
func (b *Box) Remember(older []string) {
	seen := map[string]bool{}
	for _, h := range b.history {
		seen[b.expand(h)] = true
	}
	var add [][]rune // the newest first
	for _, s := range slices.Backward(older) {
		if len(b.history)+len(add) >= Kept {
			break
		}
		if !seen[s] && strings.TrimSpace(s) != "" {
			seen[s] = true
			add = append(add, []rune(s))
		}
	}
	slices.Reverse(add)
	b.history = append(add, b.history...)
}

func (b *Box) set(s []rune) {
	b.text = slices.Clone(s)
	b.cursor = len(b.text)
}

// save keeps what there is before a change of a kind, to undo it.
func (b *Box) save(kind edit) {
	if kind != alone && kind == b.run {
		return
	}
	b.run = kind
	b.steps = append(b.steps, step{slices.Clone(b.text), b.cursor})
	if len(b.steps) > maxSteps {
		b.steps = b.steps[1:]
	}
}

func (b *Box) undo() {
	n := len(b.steps)
	if n == 0 {
		return
	}
	last := b.steps[n-1]
	b.steps = b.steps[:n-1]
	b.text, b.cursor, b.back = last.text, last.cursor, 0
}

// write inserts what was typed. A word is undone at once, with the space after it.
func (b *Box) write(s string) {
	space := strings.TrimSpace(s) == ""
	if !space || b.run != typing {
		b.save(typing)
	}
	if space {
		b.run = alone
	}
	b.insert([]rune(s))
}

func (b *Box) paste(s string) {
	if lineCount(s) <= bigLines && utf8.RuneCountInString(s) <= bigLetters {
		b.insert([]rune(s))
		return
	}
	b.pastes = append(b.pastes, s)
	b.insert([]rune{rune(-len(b.pastes))})
}

func (b *Box) insert(r []rune) {
	b.text = slices.Insert(b.text, b.cursor, r...)
	b.cursor += len(r)
	b.back = 0 // an edited entry is the new draft
}

func (b *Box) remove(from, to int, kind edit) {
	if from == to {
		return
	}
	b.save(kind)
	b.text = slices.Delete(b.text, from, to)
	b.cursor = from
	b.back = 0
}

// vertical moves a row up or down and, past the first or last, through history.
func (b *Box) vertical(kind Kind) {
	s, at := b.shown()
	p := at[b.cursor]
	rows := Lay(s, b.Width)
	i := len(rows) - 1
	for i > 0 && rows[i].Start > p {
		i--
	}
	column := 0
	for _, g := range clusters(s[rows[i].Start:p]) {
		column += cells(g)
	}
	// past a full row the cursor is seen on one of its own
	if b.Width > 0 && column >= b.Width && p == rows[i].End {
		rows = slices.Insert(rows, i+1, Line{p, p})
		i, column = i+1, 0
	}
	to := i + 1
	if kind == Up {
		to = i - 1
	}
	if to < 0 || to >= len(rows) {
		b.recall(kind)
		return
	}
	if !b.moving {
		b.goal, b.moving = column, true
	}
	row := rows[to]
	// the end of a row cut between words is the start of the next one
	soft := to+1 < len(rows) && rows[to+1].Start == row.End
	target, used := row.Start, 0
	for _, g := range clusters(s[row.Start:row.End]) {
		if used+cells(g) > b.goal || soft && target+len(g) == row.End {
			break
		}
		target, used = target+len(g), used+cells(g)
	}
	n := 0
	for n < len(b.text) && at[n+1] <= target {
		n++
	}
	for !b.boundary(n) {
		n--
	}
	if kind == Down && n <= b.cursor { // inside a summary that takes two rows
		n = b.next(b.cursor)
	}
	b.cursor = n
}

func clusters(s string) (out []string) {
	for s != "" {
		g, _ := canvas.Cluster(s)
		out = append(out, g)
		s = s[len(g):]
	}
	return out
}

func (b *Box) recall(kind Kind) {
	b.moving = false
	switch {
	case kind == Up && b.back < len(b.history):
		if b.back == 0 {
			b.draft = slices.Clone(b.text)
		}
		b.back++
	case kind == Down && b.back > 0:
		b.back--
	default:
		return
	}
	b.steps, b.run = nil, alone // they are of another message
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
	case r == '\n' || before == '\n', r < 0 || before < 0:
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
	case r < 0: // a big paste is a word of its own
		return int(r)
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
