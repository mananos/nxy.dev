package render

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// separator is the row under the header of a table, which makes it one.
var separator = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)

// columnGap are the cells left between two columns, which is what tells them apart.
const columnGap = 3

type alignment int

const (
	alignLeft alignment = iota
	alignCenter
	alignRight
)

// table is a table of markdown: its columns take a place that goes by the width.
type table struct {
	source []string // as written, for a width its columns do not fit in
	align  []alignment
	rows   [][][]span // the header first
}

// tableAt is the table that lines start with and how many of them it takes, 0 if
// they start with none.
func tableAt(lines []string) (*table, int) {
	if len(lines) < 2 || !strings.Contains(lines[0], "|") || !strings.Contains(lines[1], "|") ||
		!separator.MatchString(lines[1]) {
		return nil, 0
	}
	header, under := columnsOf(lines[0]), columnsOf(lines[1])
	if len(header) == 0 || len(header) != len(under) {
		return nil, 0
	}
	t := &table{align: make([]alignment, len(under))}
	for i, c := range under {
		switch {
		case !strings.HasSuffix(c, ":"):
		case strings.HasPrefix(c, ":"):
			t.align[i] = alignCenter
		default:
			t.align[i] = alignRight
		}
	}
	n := 2
	for n < len(lines) && strings.Contains(lines[n], "|") && !fence.MatchString(lines[n]) {
		n++
	}
	t.source = lines[:n]
	for i, l := range lines[:n] {
		if i == 1 {
			continue
		}
		cells := columnsOf(l)
		if len(cells) > len(header) { // nothing of what was written is lost
			cells = append(cells[:len(header)-1], strings.Join(cells[len(header)-1:], " | "))
		}
		out := make([][]span, len(header))
		for k := range out {
			if k < len(cells) {
				out[k] = inline(cells[k])
			}
			if i == 0 {
				out[k] = restyled(out[k], tableHead)
			}
		}
		t.rows = append(t.rows, out)
	}
	return t, n
}

// columnsOf are the texts of a row of a table. A "|" that is escaped or in code
// does not part them.
func columnsOf(l string) []string {
	l = strings.TrimPrefix(strings.TrimSpace(l), "|")
	var out []string
	var cur strings.Builder
	inCode := false
	for i := 0; i < len(l); i++ {
		switch {
		case l[i] == '\\' && i+1 < len(l) && l[i+1] == '|':
			i++
		case l[i] == '`':
			inCode = !inCode && strings.IndexByte(l[i+1:], '`') >= 0
		case l[i] == '|' && !inCode:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(l[i])
	}
	if last := strings.TrimSpace(cur.String()); last != "" {
		out = append(out, last)
	}
	return out
}

// draw is the table in rows of at most width cells: the columns that are too
// wide give room, and what is in them is cut between words.
func (t *table) draw(width int, noColor bool) []row {
	styles := theme(noColor)
	cells := make([][]row, len(t.rows))
	widths := make([]int, len(t.align))
	for y, r := range t.rows {
		cells[y] = make([]row, len(r))
		for x, spans := range r {
			cells[y][x] = cellsOf(spans, styles)
			widths[x] = max(widths[x], cells[y][x].width(), 1)
		}
	}
	room := width - columnGap*(len(widths)-1) // without what goes between the columns
	least, all := 0, 0
	for _, w := range widths {
		least, all = least+min(w, 2), all+w
	}
	if least > room { // too many columns: it is shown as written
		var out []row
		for _, l := range t.source {
			out = append(out, wrap(text(l, plain), width, noColor)...)
		}
		return out
	}
	for ; all > room; all-- {
		widths[slices.Index(widths, slices.Max(widths))]--
	}
	between := row(canvas.Cells(strings.Repeat(" ", columnGap), canvas.Style{}))
	var out []row
	for y, r := range cells {
		parts := make([][][]canvas.Cell, len(r))
		tall := 1
		for x, c := range r {
			parts[x], _ = canvas.WrapGaps(c, widths[x], 0)
			tall = max(tall, len(parts[x]))
		}
		for i := range tall {
			var line row
			for x := range r {
				var part row
				if i < len(parts[x]) {
					part = parts[x][i]
				}
				for len(part) > 0 && part[len(part)-1].Text == " " {
					part = part[:len(part)-1]
				}
				free := max(widths[x]-part.width(), 0)
				before := 0
				switch t.align[x] {
				case alignCenter:
					before = free / 2
				case alignRight:
					before = free
				}
				if x > 0 {
					line = append(line, between...)
				}
				line = append(line, canvas.Cells(strings.Repeat(" ", before), canvas.Style{})...)
				line = append(line, part...)
				if x < len(r)-1 {
					line = append(line, canvas.Cells(strings.Repeat(" ", free-before), canvas.Style{})...)
				}
			}
			out = append(out, line)
		}
		if y == 0 {
			rules := make([]string, len(widths))
			for x, w := range widths {
				rules[x] = strings.Repeat("─", w)
			}
			out = append(out, canvas.Cells(strings.Join(rules, strings.Repeat("─", columnGap)), styles[dim]))
		}
	}
	return out
}
