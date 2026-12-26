package input

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Box is the message being written. The zero value is an empty box.
//
// The cursor moves by what is seen as one character (an accent or an emoji made
// of several runes counts once), and up and down go by the rows that are seen.
//
// A big paste and an image are held as one character, negative so that nothing
// typed is taken for it. Of a big paste what is seen is its Label and what is
// sent is all of it; of an image, both are its ImageTag.
type Box struct {
	// Width is the cells of a row of the box; 0 if rows are only those of the text.
	Width int
	// Label says what is seen of a big paste.
	Label func(lines, letters int) string
	// ImageTag is the tag of the image that is the nth of its message.
	ImageTag func(n int) string

	text   []rune
	cursor int
	goal   int // column kept while moving up and down
	moving bool
	held   []held // big pastes and images, by their character

	steps []step // to undo, the last one at the end
	run   edit   // of the last step, which the same one goes on

	history [][]rune
	back    int    // how many entries back is shown, 0 for the draft
	draft   []rune // what was being written before going back
}

// held is what one character stands for: a big paste or an image.
type held struct {
	paste string
	image *chat.Image // nil for a paste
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

// keptImages is how many bytes of images the messages before keep.
const keptImages = 64 << 20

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
	n := 0
	for i, r := range b.text {
		at[i] = out.Len()
		if r >= 0 {
			out.WriteRune(r)
			continue
		}
		switch h := b.at(r); {
		case h.image != nil:
			n++
			out.WriteString(b.tag(n))
		case b.Label == nil:
			out.WriteString("[…]")
		default:
			out.WriteString(b.Label(lineCount(h.paste), utf8.RuneCountInString(h.paste)))
		}
	}
	at[len(b.text)] = out.Len()
	return out.String(), at
}

func lineCount(s string) int { return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1 }

func (b *Box) at(r rune) *held { return &b.held[-int(r)-1] }

// image is the one the character r stands for, nil if it is not one.
func (b *Box) image(r rune) *chat.Image {
	if r >= 0 {
		return nil
	}
	return b.at(r).image
}

func (b *Box) tag(n int) string {
	if b.ImageTag == nil {
		return fmt.Sprintf("[image %d]", n)
	}
	return b.ImageTag(n)
}

// expand is text with the big pastes whole.
func (b *Box) expand(text []rune) string { return b.draftOf(text).Text }

// draftOf is text as a message.
func (b *Box) draftOf(text []rune) Draft {
	var out strings.Builder
	var images []Placed
	for _, r := range text {
		switch image := b.image(r); {
		case r >= 0:
			out.WriteRune(r)
		case image != nil:
			at := out.Len()
			out.WriteString(b.tag(len(images) + 1))
			images = append(images, Placed{Image: *image, At: at, End: out.Len()})
		default:
			out.WriteString(b.at(r).paste)
		}
	}
	return Draft{Text: out.String(), Images: images}
}

// Images are those of the box, each placed in what is Shown, and which of them
// the cursor touches: the one ahead of it, or else the one behind; -1 if none.
func (b *Box) Images() ([]Placed, int) {
	_, at := b.shown()
	var out []Placed
	before, after := -1, -1
	for i, r := range b.text {
		image := b.image(r)
		if image == nil {
			continue
		}
		switch b.cursor {
		case i:
			after = len(out)
		case i + 1:
			before = len(out)
		}
		out = append(out, Placed{Image: *image, At: at[i], End: at[i+1]})
	}
	if after >= 0 {
		return out, after
	}
	return out, before
}

// tags are the stretches of what is shown that are the tag of an image.
func (b *Box) tags() (out []Line) {
	images, _ := b.Images()
	for _, p := range images {
		out = append(out, Line{p.At, p.End})
	}
	return out
}

// Attach puts an image at the cursor; with overMention it takes the place of the
// mention there is, as a name does.
func (b *Box) Attach(image chat.Image, overMention bool) {
	r := b.hold(held{image: &image})
	if overMention && b.mentioned() >= 0 {
		b.name([]rune{r})
		return
	}
	b.save(alone)
	b.insert([]rune{r})
	b.moving, b.run = false, alone
}

// Drop pastes what was dragged to the terminal and puts images in its place, as
// Swap does with what came as keys.
func (b *Box) Drop(pasted string, images []chat.Image) {
	from := b.cursor
	b.Handle(Key{Kind: Paste, Text: pasted})
	b.swap(from, images)
}

// Swap puts images, parted by a space, in place of written, which has to be what
// is just before the cursor. Undone, it gives written back, and again takes it
// out. It reports false if written is not there.
func (b *Box) Swap(written string, images []chat.Image) bool {
	old := []rune(written)
	from := b.cursor - len(old)
	if from < 0 || !slices.Equal(b.text[from:b.cursor], old) {
		return false
	}
	b.swap(from, images)
	return true
}

// swap puts images in place of what is from there to the cursor.
func (b *Box) swap(from int, images []chat.Image) {
	var put []rune
	for i, image := range images {
		if i > 0 {
			put = append(put, ' ')
		}
		put = append(put, b.hold(held{image: &image}))
	}
	// what was written is one step to undo, in however many it came
	for n := len(b.steps); n > 0; n-- {
		s := b.steps[n-1]
		if s.cursor < from || s.cursor > b.cursor || !slices.Equal(s.text, slices.Concat(b.text[:s.cursor], b.text[b.cursor:])) {
			break
		}
		b.steps = b.steps[:n-1]
	}
	written := step{slices.Clone(b.text), b.cursor}
	b.text = slices.Delete(b.text, from, b.cursor)
	b.cursor = from
	b.run = alone
	b.save(alone)
	b.text, b.cursor = slices.Clone(written.text), written.cursor
	b.save(alone)
	b.text = slices.Delete(b.text, from, b.cursor)
	b.cursor = from
	b.insert(put)
	b.moving, b.run = false, alone
}

// hold keeps h and gives the character that stands for it.
func (b *Box) hold(h held) rune {
	b.held = append(b.held, h)
	return rune(-len(b.held))
}

// fold is s with what was pasted big held as one character again.
func (b *Box) fold(s string) []rune {
	out := []rune(s)
	for n, h := range b.held {
		if h.image != nil {
			continue
		}
		whole := []rune(h.paste)
		for i := 0; i+len(whole) <= len(out); i++ {
			if out[i] == whole[0] && slices.Equal(out[i:i+len(whole)], whole) {
				out = slices.Replace(out, i, i+len(whole), rune(-n-1))
			}
		}
	}
	return out
}

// unfold is a message as the box holds it, each image where it was placed.
func (b *Box) unfold(d Draft) []rune {
	var out []rune
	from := 0
	for _, p := range d.Images {
		if p.At < from || p.End < p.At || p.End > len(d.Text) {
			continue
		}
		out = append(out, b.fold(d.Text[from:p.At])...)
		image := p.Image
		out = append(out, b.hold(held{image: &image}))
		from = p.End
	}
	return append(out, b.fold(d.Text[from:])...)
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
	if i == b.cursor || b.text[i] != '@' || i > 0 && b.text[i-1] < 0 && b.image(b.text[i-1]) == nil {
		return -1
	}
	return i
}

// Name puts s, with a space behind, in place of the mention and its @.
func (b *Box) Name(s string) { b.name([]rune(s)) }

func (b *Box) name(s []rune) {
	at := b.mentioned()
	if at < 0 {
		return
	}
	b.save(alone)
	b.text = slices.Delete(b.text, at, b.cursor)
	b.cursor = at
	spaced := b.cursor < len(b.text) && unicode.IsSpace(b.text[b.cursor])
	if !spaced {
		s = append(s, ' ')
	}
	b.insert(s)
	if spaced {
		b.cursor++
	}
	b.moving, b.run = false, alone
}

// Restore puts messages that were queued back, ahead of what is being written.
func (b *Box) Restore(queued []Draft) {
	if len(queued) == 0 {
		return
	}
	var s []rune
	for i, d := range queued {
		if i > 0 {
			s = append(s, '\n')
		}
		s = append(s, b.unfold(d)...)
	}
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
func (b *Box) Handle(k Key) (Draft, bool) {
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
	return Draft{}, false
}

func (b *Box) enter() (Draft, bool) {
	// a backslash at the end of a line asks for a new one, for terminals that
	// send neither Ctrl+J nor Alt+Enter
	if c := b.cursor; c > 0 && b.text[c-1] == '\\' && c == b.lineEnd(c) {
		b.save(alone)
		b.text[c-1] = '\n'
		b.back = 0
		return Draft{}, false
	}
	d := b.draftOf(b.text)
	if strings.TrimSpace(d.Text) == "" {
		return Draft{}, false
	}
	b.remember()
	b.set(nil)
	b.back, b.steps, b.draft, b.run = 0, nil, nil, alone
	b.release()
	return d, true
}

// remember adds what the box holds to the messages before, as the last one.
func (b *Box) remember() {
	d := b.draftOf(b.text)
	b.history = slices.DeleteFunc(b.history, func(h []rune) bool { return same(b.draftOf(h), d) })
	b.history = append(b.history, slices.Clone(b.text))
	if n := len(b.history) - Kept; n > 0 {
		b.history = slices.Delete(b.history, 0, n)
	}
	b.trimImages()
}

// same reports whether two messages say and show the same.
func same(x, y Draft) bool {
	return x.Text == y.Text && slices.EqualFunc(x.Images, y.Images, func(p, q Placed) bool {
		return p.At == q.At && p.Name == q.Name && bytes.Equal(p.Data, q.Data)
	})
}

// trimImages forgets the oldest messages with images once those of the newer
// ones take all that is kept.
func (b *Box) trimImages() {
	total := 0
	counted := map[*chat.Image]bool{}
	for i, h := range slices.Backward(slices.Clone(b.history)) {
		images := false
		for _, r := range h {
			if image := b.image(r); image != nil {
				images = true
				if !counted[image] {
					counted[image] = true
					total += len(image.Data)
				}
			}
		}
		if images && total > keptImages {
			b.history = slices.Delete(b.history, i, i+1)
		}
	}
}

// release lets go of the data of the images nothing can bring back.
func (b *Box) release() {
	used := map[rune]bool{}
	mark := func(text []rune) {
		for _, r := range text {
			if r < 0 {
				used[r] = true
			}
		}
	}
	mark(b.text)
	mark(b.draft)
	for _, h := range b.history {
		mark(h)
	}
	for _, s := range b.steps {
		mark(s.text)
	}
	for i := range b.held {
		if b.held[i].image != nil && !used[rune(-i-1)] {
			b.held[i].image = &chat.Image{}
		}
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
	b.insert([]rune{b.hold(held{paste: s})})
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
	rows := Lay(s, b.Width, b.tags()...)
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
	case r < 0: // a big paste or an image is a word of its own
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
