package render

import (
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// FindView is the box of the search: what is written in it, the number of the
// match that is current, from 1, and how many there are. The Painter counts
// them.
type FindView struct {
	Text   string
	Cursor int // byte of Text the cursor is before
	Number int
	Total  int
}

// finding is the search under way.
type finding struct {
	query []rune // folded; empty finds nothing
	// block and nth are the current match: the nth, from 0, of those of a block
	block, nth int
	// counts are the matches of the items that will not change
	counts map[int]int
}

// matches are those of one block.
type matches struct{ block, n int }

// spotted is a match on the rows of a block: the cells it takes.
type spotted []struct{ row, cell int }

// folded is r as it is compared, without case or accents, and reports false for
// an accent that goes apart from its letter. The ñ is a letter of its own.
func folded(r rune) (rune, bool) {
	// by their code points: they are compared, never drawn
	switch r = unicode.ToLower(r); {
	case r == 0x300 || r == 0x301 || r == 0x302 || r == 0x308:
		return 0, false
	case r >= 0xe0 && r <= 0xe5:
		return 'a', true
	case r == 0xe7:
		return 'c', true
	case r >= 0xe8 && r <= 0xeb:
		return 'e', true
	case r >= 0xec && r <= 0xef:
		return 'i', true
	case r >= 0xf2 && r <= 0xf6:
		return 'o', true
	case r >= 0xf9 && r <= 0xfc:
		return 'u', true
	case r == 0xfd || r == 0xff:
		return 'y', true
	}
	return r, true
}

func fold(s string) (out []rune) {
	for _, r := range s {
		if f, ok := folded(r); ok {
			out = append(out, f)
		}
	}
	return out
}

// starts are where query is in text, one after the other.
func starts(text, query []rune) (out []int) {
	if len(query) == 0 {
		return nil
	}
	for i := 0; i+len(query) <= len(text); i++ {
		if slices.Equal(text[i:i+len(query)], query) {
			out = append(out, i)
			i += len(query) - 1
		}
	}
	return out
}

// searched are the texts of a line that is searched: what is seen of it, before
// it is cut in rows.
func searched(l line) (out []string) {
	joined := func(spans []span) string {
		var b strings.Builder
		for _, s := range spans {
			b.WriteString(s.text)
		}
		return b.String()
	}
	switch {
	case l.card != nil:
		return []string{l.said}
	case l.air || l.aside:
		return nil
	case l.table != nil:
		for _, r := range l.table.rows {
			for _, cell := range r {
				out = append(out, joined(cell))
			}
		}
		return out
	}
	return []string{joined(l.spans)}
}

// texts are those of lines that are searched, folded.
func texts(lines []line) (out [][]rune) {
	for _, l := range lines {
		for _, s := range searched(l) {
			out = append(out, fold(s))
		}
	}
	return out
}

// count is how many matches of query are in texts, already folded.
func count(texts [][]rune, query []rune) (n int) {
	for _, s := range texts {
		n += len(starts(s, query))
	}
	return n
}

// within counts the matches of query in lines.
func within(lines []line, query []rune) int { return count(texts(lines), query) }

// located are the matches on the rows the lines are cut in, and how many rows
// those are.
func located(lines []line, query []rune, width int, noColor bool) (out []spotted, rows int) {
	for _, l := range margined(lines) {
		parts := pieces(l, width, noColor)
		if within([]line{l}, query) > 0 {
			var text []rune
			var at spotted // where each rune is; row -1 is of none
			search := func() {
				for _, i := range starts(text, query) {
					var found spotted
					for _, c := range at[i : i+len(query)] {
						if c.row >= 0 {
							found = append(found, c)
						}
					}
					out = append(out, found)
				}
				text, at = text[:0], at[:0]
			}
			add := func(s string, row, cell int) {
				for _, r := range fold(s) {
					text = append(text, r)
					at = append(at, struct{ row, cell int }{row, cell})
				}
			}
			for i, p := range parts {
				if p.joins {
					add(p.gap, -1, 0)
				} else {
					search()
				}
				for k := p.from; k < p.to; k++ {
					add(p.cells[k].Text, rows+i, k)
				}
			}
			search()
		}
		rows += len(parts)
	}
	return out, rows
}

// whole are the lines of block b with all of it opened, shown or not.
func (t *talk) whole(b int) []line {
	i := b / 2
	if b%2 == 0 {
		var out []line
		e, _ := slices.BinarySearchFunc(t.ends, i, func(end turnEnd, i int) int { return end.at - i })
		for ; e < len(t.ends) && (t.ends[e].at == i || i == len(t.chat.Items)); e++ {
			out = append(out, t.endsAt(e)...)
		}
		return out
	}
	if i >= len(t.chat.Items) {
		return nil
	}
	s := scene{words: t.words, chat: t.chat, current: t.current, open: folds{long: true, thought: true}, live: len(t.chat.Items)}
	return itemLines(s, i)
}

// drawn are the lines of block b as it is folded now; none of what is not shown.
func (t *talk) drawn(b int) []line {
	switch i := b / 2; {
	case b < 2*t.from:
		return nil
	case b%2 == 1 && i < len(t.chat.Items):
		return itemLines(t.scene(), i)
	}
	return t.whole(b)
}

// matched are the matches of the conversation, by block and in order, and how
// many they are.
func (t *talk) matched() (all []matches, total int) {
	f := t.find
	if f == nil || len(f.query) == 0 {
		return nil, 0
	}
	for b := 0; b <= t.last(); b++ {
		n, kept := f.counts[b]
		if !kept {
			said, known := t.said[b]
			if !known {
				said = texts(t.whole(b))
			}
			n = count(said, f.query)
			if b%2 == 1 && b/2 < len(t.chat.Items) && t.settled(b/2) {
				if f.counts == nil {
					f.counts = map[int]int{}
				}
				if t.said == nil {
					t.said = map[int][][]rune{}
				}
				f.counts[b], t.said[b] = n, said
			}
		}
		if n > 0 {
			all, total = append(all, matches{b, n}), total+n
		}
	}
	return all, total
}

// ordinal is which of all the current match is, from 1; 0 if there is none.
func (f *finding) ordinal(all []matches) int {
	before := 0
	for _, m := range all {
		if m.block == f.block {
			return before + min(f.nth, m.n-1) + 1
		}
		if m.block > f.block { // the one it was on is gone
			return max(before, 1)
		}
		before += m.n
	}
	return before
}

// pick makes current the match k of all, from 0.
func (f *finding) pick(all []matches, k int) {
	for _, m := range all {
		if k < m.n {
			f.block, f.nth = m.block, k
			return
		}
		k -= m.n
	}
}

// recut forgets how the items were cut: what is shown of them changed.
func (t *talk) recut() { t.cut, t.guessed, t.mark, t.sized = nil, nil, nil, 0 }

// reveal shows the items from i on, if i is one of those left out: from the
// message of the person that i is of.
func (t *talk) reveal(i int) bool {
	if i >= t.from {
		return false
	}
	for i > 0 && t.chat.Items[i].Kind != chat.KindUser {
		i--
	}
	t.from = max(i, 0)
	t.recut()
	return true
}

// goTo leaves p before rows under the top of what is shown, or as near as the
// end of the conversation allows.
func (t *talk) goTo(p place, before, width, height int) {
	if t.up == nil {
		t.seen = t.end(width)
	}
	p = t.back(p, before, width)
	if t.after(p, width, height) < height {
		p = t.back(t.end(width), height, width)
	}
	if t.up = &p; t.after(place{block: t.first()}, width, height+1) <= height {
		t.up = nil
	}
}

// show brings the current match into view, opening or revealing what hides it.
func (t *talk) show(width, height int) {
	f := t.find
	if height <= 0 {
		return
	}
	moved := t.reveal(max(f.block-1, 0) / 2)
	found, _ := located(t.drawn(f.block), f.query, width, t.noColor)
	if f.block%2 == 1 && len(found) < within(t.whole(f.block), f.query) && t.opened.one != f.block/2+1 {
		t.opened.one, moved = f.block/2+1, true
		t.recut()
		found, _ = located(t.drawn(f.block), f.query, width, t.noColor)
	}
	p := place{block: f.block}
	if len(found) > 0 {
		if m := found[min(f.nth, len(found)-1)]; len(m) > 0 {
			p.row = m[0].row
		}
	}
	if !moved && slices.Contains(t.shown, p) {
		return
	}
	t.goTo(p, height/3, width, height)
}

// highlight marks what was found on the rows of the last Rows, the current match
// apart from the others.
func (t *talk) highlight(rows [][]canvas.Cell, width int) {
	f := t.find
	if f == nil || len(f.query) == 0 {
		return
	}
	blocks := map[int][]spotted{}
	for y, at := range t.shown {
		if at.block < 0 {
			continue
		}
		b, ok := blocks[at.block]
		if !ok {
			b, _ = located(t.drawn(at.block), f.query, width, t.noColor)
			blocks[at.block] = b
		}
		var painted []canvas.Cell
		for k, m := range b {
			current := at.block == f.block && k == min(f.nth, len(b)-1)
			for _, c := range m {
				if c.row != at.row || c.cell >= len(rows[y]) {
					continue
				}
				if painted == nil {
					painted = slices.Clone(rows[y])
				}
				st := &painted[c.cell].Style
				switch {
				case t.noColor:
					st.Reverse, st.Bold, st.Dim = true, current, !current
				case current:
					st.Fg, st.Bg, st.Bold, st.Dim = canvas.Background, canvas.Yellow, true, false
				default:
					st.Fg, st.Bg, st.Dim = canvas.Text, canvas.Border, false
				}
			}
		}
		if painted != nil {
			rows[y] = painted
		}
	}
}

// FindOpen starts a search of the conversation, with nothing written.
func (p *Painter) FindOpen() { p.talk.find = &finding{} }

// Find searches text in all the conversation, also in what is folded and in
// what is not shown, without telling case or accents apart. It goes to the last
// match.
func (p *Painter) Find(text string) {
	f := p.talk.find
	if f == nil {
		return
	}
	f.query, f.counts = fold(Clean(text)), nil
	if all, total := p.talk.matched(); total > 0 {
		f.pick(all, total-1)
		p.talk.show(p.width, p.room)
	}
}

// FindStep goes to the match n after the current one, or before if negative;
// past an end it goes on by the other.
func (p *Painter) FindStep(n int) {
	f := p.talk.find
	if f == nil {
		return
	}
	if all, total := p.talk.matched(); total > 0 {
		f.pick(all, ((f.ordinal(all)-1+n)%total+total)%total)
		p.talk.show(p.width, p.room)
	}
}

// FindClose ends the search and leaves the conversation where it is.
func (p *Painter) FindClose() {
	t := &p.talk
	t.find = nil
	if t.up != nil && t.after(*t.up, p.width, p.room+1) <= p.room {
		t.up = nil // the end is in view: it is followed
	}
}

// Jump goes to the message of the person before the top of what is shown, or
// with n positive to the one after it; past the last one, or to one that is seen
// with the end, to the end, which is followed again.
func (p *Painter) Jump(n int) {
	t, width, height := &p.talk, p.width, p.room
	if height <= 0 || t.words == nil {
		return
	}
	var top place
	if t.up != nil {
		top = *t.up
	} else {
		top = t.back(t.end(width), height, width)
	}
	to := -1
	for i, it := range t.chat.Items {
		if it.Kind != chat.KindUser {
			continue
		}
		b := 2*i + 1
		if n < 0 && (b < top.block || b == top.block && top.row > min(i, 1)) {
			to = i
		}
		if n > 0 && b > top.block {
			to = i
			break
		}
	}
	switch {
	case to < 0 && n > 0:
		t.up = nil
	case to >= 0:
		t.reveal(to)
		p := place{2*to + 1, min(to, 1)} // under the room before it
		if n > 0 && t.after(p, width, height+1) <= height {
			t.up = nil
			return
		}
		t.goTo(p, 0, width, height)
	}
}
