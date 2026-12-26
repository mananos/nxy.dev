package render

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/syntax"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// What is behind the lines of a card that are taken off and added.
var (
	removedBehind = canvas.RGB(0x28161a)
	addedBehind   = canvas.RGB(0x122018)
	// and what changed inside one of them
	removedMarked = canvas.RGB(0x4d262d)
	addedMarked   = canvas.RGB(0x1f4a35)
)

// cardLine is a line drawn by itself, on the whole width.
func cardLine(lead int, draw func(width int, noColor bool) []row) line {
	return line{lead: lead, tail: 1, card: draw}
}

// cardLines draws an edit that ended with the lines it changed: a title with the
// file and what is known of it, and each line with its number and its sign. With
// its turn going on they are those around the change, and once it is over a few
// of those changed; opened, all that were kept, each one whole. closing: it is
// left in the terminal, so it goes without its frame and without keys.
func cardLines(w *words.Words, t step, live, open, closing bool) []line {
	out := []line{cardHead(w, t, closing)}
	changes, drawn := cardChanges(t, cardShown(t, live, open), !live && !open, open, closing)
	out = append(out, changes...)
	if notice, ok := cardNotice(w, t, drawn, open, closing); ok {
		out = append(out, notice)
	}
	if closing {
		return out
	}
	return append(out, framing("", func(width int, noColor bool) row { return frameBottom(width, edge(false, noColor)) }))
}

// framing is a line that draws the frame of a card: it is not text of it.
func framing(said string, draw func(width int, noColor bool) row) line {
	return line{card: func(width int, noColor bool) []row { return []row{draw(width, noColor)} }, air: true, said: said}
}

// framed puts the rows of a line between the sides of the card, if it has them:
// one left in the terminal has none.
func framed(closing bool, width int, noColor bool, rows ...row) []row {
	if !closing {
		for i, r := range rows {
			rows[i] = sided(r, width, edge(false, noColor))
		}
	}
	return rows
}

// cardHead is the title of a card.
func cardHead(w *words.Words, t step, closing bool) line {
	head := w.Say(verbs[chat.ActionEdit].past)
	head += strings.Repeat(" ", column(w)-Width(head))
	what, known := t.what(), t.results(w)
	if closing {
		return line{spans: []span{{head, dim}, {what, plain}}, hang: column(w), right: right(known)}
	}
	var added, removed int
	if t.Lines != nil {
		added, removed = t.Lines.Added, t.Lines.Removed
	}
	return framing(head+what, func(width int, noColor bool) row {
		return cardTitle(head, what, known, proportion(added, removed, noColor), width, noColor)
	})
}

// cardShown are the changes of an edit that its card goes through.
func cardShown(t step, live, open bool) []chat.Change {
	if !live || open {
		return t.Changes
	}
	shown := t.Changes[:min(len(t.Changes), cardRows)]
	total := 0
	if t.Lines != nil {
		total = t.Lines.Added + t.Lines.Removed
	}
	// with one change left out, it goes in the place of the notice of it
	if next := slices.IndexFunc(t.Changes[len(shown):], changed); next >= 0 && total-countChanged(shown) == 1 {
		shown = t.Changes[:len(shown)+next+1]
	}
	return shown
}

// countChanged is how many of some lines were added or taken off.
func countChanged(changes []chat.Change) (n int) {
	for _, c := range changes {
		if changed(c) {
			n++
		}
	}
	return n
}

// cardChanges draws each line of a card with its highlighting, and tells how many
// of those changed are drawn. folded: only a few of those changed, and none of
// those around them.
func cardChanges(t step, shown []chat.Change, folded, open, closing bool) (out []line, drawn int) {
	digits := 1
	for _, c := range t.Changes {
		digits = max(digits, len(strconv.Itoa(c.Number)))
	}
	most := outputLines // of those changed, in a folded one
	if t.Lines != nil && t.Lines.Added+t.Lines.Removed == most+1 {
		most++ // the notice would take the row of the only one left
	}
	marks := changedParts(shown)
	code := highlighting{lang: syntax.ForFile(t.what())}
	for i, c := range shown {
		if folded && drawn == most {
			break
		}
		tokens := code.line(c)
		if changed(c) {
			drawn++
		} else if folded {
			continue
		}
		lead := digits + 7 // up to the text of the change
		if c.Sign == chat.ChangeCut {
			lead = 1
		}
		mark := marks[i]
		drawnLine := cardLine(lead, func(width int, noColor bool) []row {
			return framed(closing, width, noColor, changeRows(c, tokens, mark, digits, width-2, open, noColor)...)
		})
		if c.Sign != chat.ChangeCut {
			drawnLine.said = changeText(c)
		}
		out = append(out, drawnLine)
	}
	return out, drawn
}

// highlighting is how far the code of a card has been highlighted: what a line
// leaves open goes on in the next one of its side, that of what was before and
// that of what is now.
type highlighting struct {
	lang          *syntax.Lang
	before, after syntax.State
}

// line are the parts of the next line of the card.
func (h *highlighting) line(c chat.Change) (tokens []syntax.Token) {
	switch c.Sign {
	case chat.ChangeRemoved:
		tokens, h.before = syntax.Line(h.lang, changeText(c), h.before)
	case chat.ChangeAdded:
		tokens, h.after = syntax.Line(h.lang, changeText(c), h.after)
	case chat.ChangeKept:
		_, h.before = syntax.Line(h.lang, changeText(c), h.before)
		tokens, h.after = syntax.Line(h.lang, changeText(c), h.after)
	case chat.ChangeCut:
		h.before, h.after = syntax.State{}, syntax.State{}
	}
	return tokens
}

// cardNotice says what is left out of a card, if anything is. It is counted by
// what changed: the lines around it that were not kept or shown are not missed.
func cardNotice(w *words.Words, t step, drawn int, open, closing bool) (line, bool) {
	left := 0
	if t.Lines != nil {
		left = t.Lines.Added + t.Lines.Removed
	}
	if left -= drawn; left <= 0 {
		return line{}, false
	}
	said := w.Say("shell.card.more", "n", left)
	if !open && !closing && countChanged(t.Changes) > drawn {
		said = w.Say("shell.fold.long", "said", said)
	}
	return cardLine(3, func(width int, noColor bool) []row {
		return framed(closing, width, noColor, canvas.Cells("  "+said, ink(canvas.Faint, noColor)))
	}), true
}

// proportion is a line that tells how much of an edit was added and how much
// taken off. Only the colors say it, so without them there is none.
func proportion(added, removed int, noColor bool) []canvas.Cell {
	const n = 8
	total := added + removed
	if noColor || total <= 0 {
		return nil
	}
	plus := (added*n + total/2) / total
	if added > 0 {
		plus = max(plus, 1)
	}
	if removed > 0 {
		plus = min(plus, n-1)
	}
	return append(canvas.Cells(strings.Repeat("━", plus), ink(canvas.Good, false)),
		canvas.Cells(strings.Repeat("━", n-plus), ink(canvas.Bad, false))...)
}

// changed reports whether a line was added or taken off.
func changed(c chat.Change) bool {
	return c.Sign == chat.ChangeAdded || c.Sign == chat.ChangeRemoved
}

// changeText is the text of a change as it is drawn.
func changeText(c chat.Change) string {
	return strings.ReplaceAll(Clean(strings.TrimSuffix(c.Text, "\r")), "\n", " ")
}

// part is what of a line changed: the bytes from one to before the other.
type part struct{ from, to int }

// changedParts finds, for each line added, the one taken off that it keeps the
// most of, and what differs between the two. One that keeps less than half of it
// is another line, and nothing is marked.
func changedParts(changes []chat.Change) []part {
	out := make([]part, len(changes))
	best := make([]int, len(changes)) // bytes kept by the pair of each line
	for i, a := range changes {
		if a.Sign != chat.ChangeAdded {
			continue
		}
		added := changeText(a)
		for k, r := range changes {
			if r.Sign != chat.ChangeRemoved {
				continue
			}
			removed := changeText(r)
			head, tail := common(removed, added)
			kept := head + tail
			if n := len(strings.TrimSpace(removed)); n == 0 || 2*kept < n {
				continue
			}
			head, tail = wholeWords(removed, added, head, tail)
			if kept > best[i] {
				best[i], out[i] = kept, part{head, len(added) - tail}
			}
			if kept > best[k] {
				best[k], out[k] = kept, part{head, len(removed) - tail}
			}
		}
	}
	return out
}

// common are the bytes of whole characters that two texts start and end with.
func common(a, b string) (head, tail int) {
	for head < len(a) && head < len(b) {
		r, n := utf8.DecodeRuneInString(a[head:])
		if other, _ := utf8.DecodeRuneInString(b[head:]); other != r {
			break
		}
		head += n
	}
	for tail < len(a)-head && tail < len(b)-head {
		r, n := utf8.DecodeLastRuneInString(a[:len(a)-tail])
		if other, _ := utf8.DecodeLastRuneInString(b[:len(b)-tail]); other != r {
			break
		}
		tail += n
	}
	return head, tail
}

// wholeWords takes off what two texts start and end with the part of a word
// that goes on differently in one of them, so that what changed is told by whole
// words.
func wholeWords(a, b string, head, tail int) (int, int) {
	first := func(s string) bool { r, _ := utf8.DecodeRuneInString(s); return inWord(r) }
	last := func(s string) bool { r, _ := utf8.DecodeLastRuneInString(s); return inWord(r) }
	if first(a[head:]) || first(b[head:]) {
		for head > 0 && last(a[:head]) {
			_, n := utf8.DecodeLastRuneInString(a[:head])
			head -= n
		}
	}
	if last(a[:len(a)-tail]) || last(b[:len(b)-tail]) {
		for tail > 0 && first(a[len(a)-tail:]) {
			_, n := utf8.DecodeRuneInString(a[len(a)-tail:])
			tail -= n
		}
	}
	return head, tail
}

// inWord reports whether a character is of a word.
func inWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// ink is the style of a text of a card, which without color is that of the
// terminal.
func ink(fg canvas.Color, noColor bool) canvas.Style {
	if noColor {
		return canvas.Style{}
	}
	return canvas.Style{Fg: fg}
}

// behind cuts cells to a row and, with color, puts bg behind all of it.
func behind(cells []canvas.Cell, bg canvas.Color, width int, noColor bool) row {
	out := row(canvas.Truncate(cells, width))
	if noColor || bg == 0 {
		return out
	}
	for used := out.width(); used < width; used++ {
		out = append(out, canvas.Cell{Text: " ", Width: 1})
	}
	painted := make(row, len(out))
	for i, c := range out {
		c.Style.Bg = bg
		painted[i] = c
	}
	return painted
}

// cardTitle is the line over a card: the verb and the file, with what is known of
// the edit at the end.
func cardTitle(head, what string, known []string, bar []canvas.Cell, width int, noColor bool) row {
	var end []canvas.Cell
	for i, part := range known {
		if i > 0 {
			end = append(end, canvas.Cells("   ", canvas.Style{})...)
		}
		for k, word := range strings.Split(part, " ") {
			if k > 0 {
				end = append(end, canvas.Cells(" ", canvas.Style{})...)
			}
			color := canvas.Faint
			switch {
			case strings.HasPrefix(word, "+"):
				color = canvas.Good
			case strings.HasPrefix(word, "-"):
				color = canvas.Bad
			}
			end = append(end, canvas.Cells(word, ink(color, noColor))...)
		}
	}
	if len(bar) > 0 && row(end).width()+len(bar)+Width(head)+Width(what)+11 <= width {
		end = append(append(end, canvas.Cells("  ", canvas.Style{})...), bar...)
	}
	name := ink(canvas.Text, noColor)
	name.Bold = true
	cells := append(canvas.Cells(head, ink(canvas.Secondary, noColor)), canvas.Cells(what, name)...)
	return frameTop(cells, end, width, edge(false, noColor))
}

// changeRows are a line of an edit: its number, its sign and its text, cut to a
// row, or whole in the rows it takes.
func changeRows(c chat.Change, tokens []syntax.Token, changed part, digits, width int, whole, noColor bool) []row {
	bg, mark, marked := canvas.Color(0), canvas.Faint, canvas.Color(0)
	switch c.Sign {
	case chat.ChangeAdded:
		bg, mark, marked = addedBehind, canvas.Good, addedMarked
	case chat.ChangeRemoved:
		bg, mark, marked = removedBehind, canvas.Bad, removedMarked
	case chat.ChangeCut:
		cut := "  " + strings.Repeat(" ", digits-1) + "…"
		return []row{behind(canvas.Cells(cut, ink(canvas.Faint, noColor)), bg, width, noColor)}
	}
	number := strconv.Itoa(c.Number)
	cells := canvas.Cells("  "+strings.Repeat(" ", digits-len(number))+number+" ", ink(canvas.Faint, noColor))
	cells = append(cells, canvas.Cells(string(c.Sign)+"  ", ink(mark, noColor))...)
	start := len(cells)
	code, at := codeCells(tokens, noColor), 0
	// drawn cuts to a row the prefix and some of the code, and marks in it what
	// changed
	drawn := func(prefix, some []canvas.Cell) row {
		out := behind(append(slices.Clip(prefix), some...), bg, width, noColor)
		if noColor || changed.to <= changed.from {
			return out
		}
		for i := start; i < min(len(out), start+len(some)) && at < changed.to; i++ {
			if at >= changed.from {
				out[i].Style.Bg = marked
			}
			at += len(out[i].Text)
		}
		return out
	}
	if !whole {
		return []row{drawn(cells, code)}
	}
	var out []row
	prefix, room := cells, max(width-start, 2)
	for {
		n, used := 0, 0
		for n < len(code) && used+code[n].Width <= room {
			used += code[n].Width
			n++
		}
		out = append(out, drawn(prefix, code[:n]))
		if code = code[n:]; n == 0 || len(code) == 0 {
			return out
		}
		prefix = canvas.Cells(strings.Repeat(" ", start), canvas.Style{})
	}
}

// codeCells are the cells of the parts of a line of code.
func codeCells(tokens []syntax.Token, noColor bool) []canvas.Cell {
	styles := theme(noColor)
	var out []canvas.Cell
	for _, t := range tokens {
		out = append(out, canvas.Cells(t.Text, styles[codeStyles[t.Kind]])...)
	}
	return out
}
