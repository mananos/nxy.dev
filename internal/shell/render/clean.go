package render

import (
	"strconv"
	"strings"
)

const esc = 0x1b

// Clean removes from a text of someone else everything that would give the
// terminal an order: escape sequences, control characters and the marks that
// reorder what is shown. Only "\n" is left to move the cursor: tabs become
// spaces and a lone "\r" a new line.
func Clean(s string) string { return clean(s, "    ") }

// CleanReply is Clean for a text that goes elsewhere than the screen, where its
// tabs are kept: what the screen hides does not go with it.
func CleanReply(s string) string { return clean(s, "\t") }

func clean(s, tab string) string {
	s = strings.ToValidUTF8(s, "\ufffd")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out strings.Builder
	skip := 0 // bytes of a sequence that was already taken
	for i, r := range s {
		if i < skip {
			continue
		}
		switch {
		case r == esc:
			skip = i + sequence(s[i:])
		case r == '\n' || r == '\r':
			out.WriteByte('\n')
		case r == '\t':
			out.WriteString(tab)
		case control(r), reorders(r):
		case r == 0x2028 || r == 0x2029:
			out.WriteByte(' ')
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func control(r rune) bool { return r < 0x20 || r >= 0x7f && r < 0xa0 }

// reorders reports whether r changes the order in which text is shown.
func reorders(r rune) bool {
	return r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

// visible is for a text that is going to run or be written: nothing is taken
// off it, and what would give the terminal an order is shown escaped, as "\x1b".
// "\n" and "\t" are left for Clean, and "\r\n" is a new line.
func visible(s string) string {
	s = strings.ToValidUTF8(s, "\ufffd")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out strings.Builder
	for _, r := range s {
		if r != '\n' && r != '\t' && (control(r) || reorders(r) || r == 0x2028 || r == 0x2029) {
			quoted := strconv.QuoteRune(r)
			out.WriteString(quoted[1 : len(quoted)-1])
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// sequence is the length of the escape sequence s starts with.
func sequence(s string) int {
	if len(s) < 2 {
		return 1
	}
	between := func(i int, from, to byte) bool { return i < len(s) && s[i] >= from && s[i] <= to }
	switch c := s[1]; {
	case c == '[': // CSI
		i := 2
		for between(i, 0x20, 0x3f) {
			i++
		}
		if between(i, 0x40, 0x7e) {
			i++
		}
		return i
	case strings.IndexByte("]PX^_", c) >= 0: // a string, up to BEL or ESC \
		line, _, _ := strings.Cut(s, "\n")
		for i := 2; i < len(line); i++ {
			switch {
			case line[i] == '\a':
				return i + 1
			case strings.HasPrefix(line[i:], "\x1b\\"), strings.HasPrefix(line[i:], "\u009c"):
				return i + 2
			}
		}
		return 2 // never ended: what follows is shown as text
	case c >= 0x20 && c <= 0x2f:
		i := 2
		for between(i, 0x20, 0x2f) {
			i++
		}
		if between(i, 0x30, 0x7e) {
			i++
		}
		return i
	case c >= 0x30 && c <= 0x7e:
		return 2
	}
	return 1
}

// oneLine is a text of someone else on a single line.
func oneLine(s string) string { return strings.Join(strings.Fields(Clean(s)), " ") }
