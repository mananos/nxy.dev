package render

import (
	"slices"
	"strings"
)

// stream is the text that is coming out, of which only what is new is cut: the
// lines that are whole keep their rows.
type stream struct {
	width int
	text  string // the whole lines already cut, as they came
	begun bool   // something other than empty lines is in them
	open  block  // of code, left open after them
	rows  []row  // of them
	tall  int    // the rows of the item on the last cut
}

// closed are the bytes of some whole lines that can be cut for good: up to the
// last one that no table that goes on can take. mark is the fence of the block
// of code open before them.
func closed(s, mark string) int {
	n, at := 0, 0
	for _, l := range strings.SplitAfter(s, "\n") {
		if l == "" {
			continue
		}
		at += len(l)
		l = Clean(strings.TrimSuffix(l, "\n"))
		inCode := mark != ""
		if m := fence.FindStringSubmatch(l); m != nil && (mark == "" || mark == m[1]) {
			if mark == "" {
				mark = m[1]
			} else {
				mark = ""
			}
			inCode = true
		}
		if inCode || !strings.Contains(l, "|") {
			n = at
		}
	}
	return n
}

// streaming are the rows of item i, a text that may still grow.
func (t *talk) streaming(i, width int) []row {
	text := t.chat.Items[i].Text
	s := t.streams[i]
	if s == nil || s.width != width || !strings.HasPrefix(text, s.text) {
		s = &stream{width: width}
		if t.streams == nil {
			t.streams = map[int]*stream{}
		}
		t.streams[i] = s
	}
	rest := text[len(s.text):]
	// a line is whole once something follows it: the empty ones at the end of a
	// text are not shown
	for end := len(rest); ; {
		k := strings.LastIndexByte(rest[:end], '\n')
		if k < 0 {
			break
		}
		if strings.Trim(Clean(rest[k+1:]), "\n") == "" {
			end = k
			continue
		}
		n := closed(rest[:k+1], s.open.mark)
		if n == 0 {
			break
		}
		part := Clean(rest[:n])
		if !s.begun {
			part = strings.TrimLeft(part, "\n")
		}
		if part != "" {
			s.begun = true
			lines := markdownFrom(strings.TrimSuffix(part, "\n"), &s.open)
			s.rows = append(s.rows, wrapAll(margined(lines), width, t.noColor)...)
		}
		s.text, rest = text[:len(s.text)+n], rest[n:]
		break
	}
	out := slices.Clip(s.rows)
	tail := strings.TrimRight(Clean(rest), "\n")
	if !s.begun {
		tail = strings.TrimLeft(tail, "\n")
	}
	if tail != "" {
		open := s.open
		out = append(out, wrapAll(margined(markdownFrom(tail, &open)), width, t.noColor)...)
	}
	if i > 0 && len(out) > 0 { // the room before it
		out = append(wrapAll([]line{{}}, width, t.noColor), out...)
	}
	s.tall = len(out)
	return out
}
