package canvas

import "strings"

const esc = 0x1b

// Clean removes from a text of someone else everything that would give the
// terminal an order: escape sequences, control characters and the marks that
// reorder what is shown. Only "\n" is left to move the cursor: each tab becomes
// tab and a lone "\r" a new line.
func Clean(s, tab string) string {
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
		case Control(r), Reorders(r):
		case r == 0x2028 || r == 0x2029:
			out.WriteByte(' ')
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Control reports whether r is a control character.
func Control(r rune) bool { return r < 0x20 || r >= 0x7f && r < 0xa0 }

// Reorders reports whether r changes the order in which text is shown.
func Reorders(r rune) bool {
	return r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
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
