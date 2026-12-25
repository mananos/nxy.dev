package render

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// cardRows is the most that is shown of the lines of an edit.
const cardRows = 20

// What is behind the lines of a card that are taken off and added.
var (
	removedBehind = canvas.RGB(0x28161a)
	addedBehind   = canvas.RGB(0x122018)
	// and what changed inside one of them
	removedMarked = canvas.RGB(0x4d262d)
	addedMarked   = canvas.RGB(0x1f4a35)
)

// keywords are words of the languages most edited that have their own color.
var keywords = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(keywordList) {
		out[w] = true
	}
	return out
}()

const keywordList = "as async await break case catch chan class const continue def default defer delete do elif else enum export extends false final finally fn for from func function go if impl import in interface is let map match mod mut new nil None not null or package pub range return select self static struct super switch this throw trait true True False try type use var void while with yield"

// cardLine is a line drawn by itself, on the whole width.
func cardLine(lead int, draw func(width int, noColor bool) row) line {
	return line{lead: lead, tail: 1, card: draw}
}

// cardLines draws an edit that ended with the lines it changed: a title with the
// file and what is known of it, and each line with its number and its sign.
func cardLines(w *words.Words, t step) []line {
	head := w.Say(verbs[chat.ActionEdit].past)
	head += strings.Repeat(" ", column(w)-Width(head))
	what, known := t.what(), t.results(w)
	var added, removed int
	if t.Lines != nil {
		added, removed = t.Lines.Added, t.Lines.Removed
	}
	// the lines that draw the frame are not text of the card
	framing := func(draw func(width int, noColor bool) row) line {
		return line{card: draw, air: true}
	}
	out := []line{framing(func(width int, noColor bool) row {
		return cardTitle(head, what, known, proportion(added, removed, noColor), width, noColor)
	})}

	digits := 1
	for _, c := range t.Changes {
		digits = max(digits, len(strconv.Itoa(c.Number)))
	}
	shown := t.Changes[:min(len(t.Changes), cardRows)]
	marks := changedParts(shown)
	for i, c := range shown {
		lead := digits + 7 // up to the text of the change
		if c.Sign == chat.ChangeCut {
			lead = 1
		}
		mark := marks[i]
		out = append(out, cardLine(lead, func(width int, noColor bool) row {
			return sided(changeRow(c, mark, digits, width-2, noColor), width, edge(false, noColor))
		}))
	}
	// what is left out is counted by what changed: the lines around it that were
	// not kept or shown are not missed
	left := 0
	if t.Lines != nil {
		left = t.Lines.Added + t.Lines.Removed
	}
	for _, c := range shown {
		if c.Sign == chat.ChangeAdded || c.Sign == chat.ChangeRemoved {
			left--
		}
	}
	if left > 0 {
		said := w.Say("shell.card.more", "n", left)
		out = append(out, cardLine(3, func(width int, noColor bool) row {
			return sided(canvas.Cells("  "+said, ink(canvas.Faint, noColor)), width, edge(false, noColor))
		}))
	}
	return append(out, framing(func(width int, noColor bool) row { return frameBottom(width, edge(false, noColor)) }))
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

// changeRow is a line of an edit: its number, its sign and its text.
func changeRow(c chat.Change, changed part, digits, width int, noColor bool) row {
	bg, mark, marked := canvas.Color(0), canvas.Faint, canvas.Color(0)
	switch c.Sign {
	case chat.ChangeAdded:
		bg, mark, marked = addedBehind, canvas.Good, addedMarked
	case chat.ChangeRemoved:
		bg, mark, marked = removedBehind, canvas.Bad, removedMarked
	case chat.ChangeCut:
		cut := "  " + strings.Repeat(" ", digits-1) + "…"
		return behind(canvas.Cells(cut, ink(canvas.Faint, noColor)), bg, width, noColor)
	}
	number := strconv.Itoa(c.Number)
	cells := canvas.Cells("  "+strings.Repeat(" ", digits-len(number))+number+" ", ink(canvas.Faint, noColor))
	cells = append(cells, canvas.Cells(string(c.Sign)+"  ", ink(mark, noColor))...)
	start := len(cells)
	out := behind(append(cells, codeCells(changeText(c), noColor)...), bg, width, noColor)
	if noColor || changed.to <= changed.from {
		return out
	}
	at := 0
	for i := start; i < len(out) && at < changed.to; i++ {
		if at >= changed.from {
			out[i].Style.Bg = marked
		}
		at += len(out[i].Text)
	}
	return out
}

// codeCells are the cells of a line of code, with a soft color for key words and for
// the names of what is called.
func codeCells(text string, noColor bool) []canvas.Cell {
	var out []canvas.Cell
	for text != "" {
		end := strings.IndexFunc(text, func(r rune) bool { return !inWord(r) })
		color := canvas.Text
		switch {
		case end == 0: // up to the next word
			if end = strings.IndexFunc(text, inWord); end < 0 {
				end = len(text)
			}
		default:
			if end < 0 {
				end = len(text)
			}
			switch {
			case keywords[text[:end]]:
				color = canvas.Keyword
			case strings.HasPrefix(text[end:], "("):
				color = canvas.Name
			}
		}
		out = append(out, canvas.Cells(text[:end], ink(color, noColor))...)
		text = text[end:]
	}
	return out
}
