// Package syntax cuts a line of code in the parts that have their own color. It
// knows no grammar: only key words, names, texts, numbers and comments.
package syntax

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind is what a part of a line is.
type Kind int

const (
	Plain Kind = iota
	Keyword
	Name // of what is called, or of a field
	String
	Number
	Comment
	Added // the lines of a diff
	Removed
)

// Token is a part of a line.
type Token struct {
	Text string
	Kind Kind
}

// State is what a line leaves open for the next one: a comment or a text of
// several lines. The zero State is that of nothing open.
type State struct {
	close  string
	kind   Kind
	escape bool
}

// Line cuts a line of a language, without "\n", after the lines that left st. The
// parts put together are the line. Of a nil language it is all Plain.
func Line(l *Lang, text string, st State) ([]Token, State) {
	var out []Token
	add := func(s string, k Kind) {
		if s == "" {
			return
		}
		if n := len(out); n > 0 && k == Plain && out[n-1].Kind == Plain {
			out[n-1].Text += s
			return
		}
		out = append(out, Token{s, k})
	}
	if l == nil {
		add(text, Plain)
		return out, State{}
	}
	if l.diff {
		add(text, diffKind(text))
		return out, State{}
	}
	i := 0
	// enclosed takes what is open from i up to its end, looked for from at.
	enclosed := func(at int, open State) {
		end, closed := closing(text, at, open)
		add(text[i:end], open.kind)
		i = end
		st = State{}
		if !closed && open.close != "" {
			st = open
		}
	}
	if st.close != "" {
		enclosed(0, st)
	}
next:
	for i < len(text) {
		rest := text[i:]
		for _, c := range l.blocks {
			if strings.HasPrefix(rest, c[0]) {
				enclosed(i+len(c[0]), State{c[1], Comment, false})
				continue next
			}
		}
		for _, mark := range l.comments {
			if strings.HasPrefix(rest, mark) && (!l.spaced || i == 0 || text[i-1] == ' ' || text[i-1] == '\t') {
				add(rest, Comment)
				break next
			}
		}
		for _, q := range l.quotes {
			if !strings.HasPrefix(rest, q.open) || q.char && !isChar(rest) || q.value && (i == 0 || text[i-1] != '=') {
				continue
			}
			open := State{q.close, String, q.escape}
			end, closed := closing(text, i+len(q.open), open)
			if l.quotedKeys && strings.HasPrefix(strings.TrimLeft(text[end:], " \t"), ":") {
				open.kind = Name
			}
			add(text[i:end], open.kind)
			i = end
			if !closed && q.multiline {
				st = open
			}
			continue next
		}
		r, size := utf8.DecodeRuneInString(rest)
		switch {
		case unicode.IsDigit(r):
			n := 1
			for n < len(rest) && (rest[n] == '.' || rest[n] == '_' || rest[n] == '%' && l.css || isAlnum(rest[n])) {
				n++
			}
			add(rest[:n], Number)
			i += n
		case l.css && r == '#' && hexColor(rest) > 0:
			n := hexColor(rest)
			add(rest[:n], Number)
			i += n
		case r == '_' || unicode.IsLetter(r):
			n := size
			for n < len(rest) {
				r, size := utf8.DecodeRuneInString(rest[n:])
				if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !(r == '-' && l.dashes) {
					break
				}
				n += size
			}
			add(rest[:n], l.word(text[:i], rest[:n], rest[n:]))
			i += n
		default:
			add(rest[:size], Plain)
			i += size
		}
	}
	return out, st
}

// word is the kind of a word, between what is before and after it.
func (l *Lang) word(before, w, after string) Kind {
	key := w
	if l.fold {
		key = strings.ToLower(w)
	}
	switch {
	case l.tags && (strings.HasSuffix(before, "<") || strings.HasSuffix(before, "</")):
		return Keyword
	case l.key != "" && isKey(l.key, after):
		return Name
	case l.words[key]:
		return Keyword
	case !l.noCalls && strings.HasPrefix(after, "("):
		return Name
	}
	return Plain
}

// isKey reports whether what follows a word makes it the name of a field. A ":"
// is followed by room, or else it is part of a value.
func isKey(mark, after string) bool {
	after, ok := strings.CutPrefix(strings.TrimLeft(after, " \t"), mark)
	return ok && (mark != ":" || after == "" || after[0] == ' ' || after[0] == '\t')
}

// closing is where what is open ends, looked for from at, and whether it does.
func closing(text string, at int, open State) (int, bool) {
	for i := at; i < len(text); i++ {
		if open.escape && text[i] == '\\' {
			i++
			continue
		}
		if strings.HasPrefix(text[i:], open.close) {
			return i + len(open.close), true
		}
	}
	return len(text), false
}

// isChar reports whether s starts with one character between quotes: in rust a
// lone quote names a lifetime.
func isChar(s string) bool {
	if len(s) < 3 {
		return false
	}
	if s[1] == '\\' {
		return strings.IndexByte(s[2:], '\'') >= 0
	}
	_, n := utf8.DecodeRuneInString(s[1:])
	return 1+n < len(s) && s[1+n] == '\''
}

func isAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// hexColor is the length of the color of css that s starts with, or 0.
func hexColor(s string) int {
	n := 1
	for n < len(s) && isAlnum(s[n]) {
		n++
	}
	if strings.Trim(s[1:n], "0123456789abcdefABCDEF") != "" || n != 4 && n != 5 && n != 7 && n != 9 {
		return 0
	}
	return n
}

func diffKind(s string) Kind {
	switch {
	case strings.HasPrefix(s, "@@"), strings.HasPrefix(s, "+++"), strings.HasPrefix(s, "---"):
		return Comment
	case strings.HasPrefix(s, "+"):
		return Added
	case strings.HasPrefix(s, "-"):
		return Removed
	}
	return Plain
}
