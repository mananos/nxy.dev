package render

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/syntax"
)

var (
	heading = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	bullet  = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	number  = regexp.MustCompile(`^(\s*\d{1,9}[.)]\s+)(.*)$`)
	fence   = regexp.MustCompile("^\\s*(```|~~~)")
	divider = regexp.MustCompile(`^\s{0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
)

// block is a block of code left open; the zero one is none.
type block struct {
	mark  string // its fence
	lang  *syntax.Lang
	state syntax.State // of the line before
}

// markdown draws headings, lists, tables, code, links and emphasis of a clean
// text. A line does not change what was drawn of those before it, but for those
// of a table that goes on, and what is still half written is shown as it is.
func markdown(s string) []line { return markdownFrom(s, new(block)) }

// markdownFrom is markdown of what follows other lines: open is the block of
// code they left open, and is left as these lines leave it.
func markdownFrom(s string, open *block) []line {
	var out []line
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if m := fence.FindStringSubmatch(l); m != nil && (open.mark == "" || open.mark == m[1]) {
			if open.mark == "" {
				label := language(l[len(m[0]):])
				*open = block{mark: m[1], lang: syntax.Find(label)}
				out = append(out, codeEdge(label))
			} else {
				*open = block{}
				out = append(out, codeEdge(""))
			}
			continue
		}
		if open.mark != "" {
			var tokens []syntax.Token
			tokens, open.state = syntax.Line(open.lang, l, open.state)
			spans := []span{{"  ", plain}}
			for _, t := range tokens {
				spans = append(spans, span{t.Text, codeStyles[t.Kind]})
			}
			out = append(out, line{spans: spans, hang: 2, lead: 2, stripe: canvas.CodeBg})
			continue
		}
		if t, n := tableAt(lines[i:]); n > 0 {
			out = append(out, line{spans: []span{{"", plain}}, table: t})
			i += n - 1
		} else if m := heading.FindStringSubmatch(l); m != nil {
			out = append(out, headingLine(len(l)-len(strings.TrimLeft(l, "#")), m[1]))
		} else if divider.MatchString(l) { // before the lists: "- - -" is one
			out = append(out, line{spans: []span{{"", plain}}, fill: true, aside: true})
		} else if m := bullet.FindStringSubmatch(l); m != nil {
			lead := m[1] + "· "
			out = append(out, line{spans: append([]span{{lead, plain}}, inline(m[2])...), hang: Width(lead)})
		} else if m := number.FindStringSubmatch(l); m != nil {
			out = append(out, line{spans: append([]span{{m[1], plain}}, inline(m[2])...), hang: Width(m[1])})
		} else if quoted, ok := strings.CutPrefix(l, ">"); ok {
			out = append(out, line{spans: append([]span{{"│ ", dim}}, inline(strings.TrimPrefix(quoted, " "))...), hang: 2, lead: 2})
		} else {
			out = append(out, line{spans: inline(l)})
		}
	}
	return out
}

// headingLine is a heading of a level: the first has a rule after it, the second
// only its color, and the rest are bold.
func headingLine(level int, title string) line {
	switch level {
	case 1:
		return line{spans: append(restyled(inline(title), headingTop), span{" ", plain}), fill: true}
	case 2:
		return line{spans: restyled(inline(title), headingSecond)}
	}
	return line{spans: restyled(inline(title), bold)}
}

// restyled gives a style to the spans that have none of their own.
func restyled(spans []span, st style) []span {
	for i := range spans {
		if spans[i].style == plain {
			spans[i].style = st
		}
	}
	return spans
}

// language is the name after the fence that opens a block of code.
func language(info string) string {
	fields := strings.Fields(strings.TrimLeft(info, "`~{."))
	if len(fields) == 0 {
		return ""
	}
	name := strings.TrimRight(fields[0], "}")
	if r := []rune(name); len(r) > 20 {
		name = string(r[:20]) + "…"
	}
	return name
}

// codeEdge is the row of room over or under a block of code, with the name of
// its language at the right. It is not copied.
func codeEdge(label string) line {
	out := line{spans: []span{{"", plain}}, stripe: canvas.CodeBg, aside: true}
	if label != "" {
		out.right = []span{{label, codeLang}, {"  ", plain}}
	}
	return out
}

var codeStyles = [...]style{syntax.Plain: codeText, syntax.Keyword: codeKeyword, syntax.Name: codeName,
	syntax.String: codeString, syntax.Number: codeNumber, syntax.Comment: codeComment,
	syntax.Added: codeAdded, syntax.Removed: codeRemoved}

var marks = []struct {
	mark  string
	style style
}{{"`", code}, {"**", bold}, {"*", italic}}

// inline splits a line by its links and emphasis. A mark that is not closed is
// text.
func inline(s string) []span {
	var out []span
	from := 0
	for i := 0; i < len(s); i++ {
		if spans, n := linkAt(s, i); n > 0 {
			out = append(append(out, span{s[from:i], plain}), spans...)
			from = i + n
			i = from - 1
			continue
		}
		for _, m := range marks {
			if !strings.HasPrefix(s[i:], m.mark) {
				continue
			}
			start := i + len(m.mark)
			n := strings.Index(s[start:], m.mark)
			// "2 * 3 * 4" is not emphasis
			if n <= 0 || m.style != code && (s[start] == ' ' || s[start+n-1] == ' ') {
				i = start - 1
				break
			}
			inner := []span{{s[start : start+n], m.style}}
			if m.style != code { // what is emphasized may have links
				inner = restyled(inline(s[start:start+n]), m.style)
			}
			out = append(append(out, span{s[from:i], plain}), inner...)
			from = start + n + len(m.mark)
			i = from - 1
			break
		}
	}
	return append(out, span{s[from:], plain})
}

// linkAt is what is drawn of a link that starts at s[i] and the bytes it takes,
// 0 if none does: [text](address), <address> or an address on its own.
func linkAt(s string, i int) ([]span, int) {
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	inWord := unicode.IsLetter(before) || unicode.IsDigit(before)
	switch rest := s[i:]; {
	case rest[0] == '[' && !inWord: // "arr[i](x)" is not one
		label, dest, n := labeled(rest)
		if n == 0 {
			return nil, 0
		}
		out := restyled(inline(label), linkText)
		// the address is shown too, to be copied in any terminal
		if dest != label && dest != "mailto:"+label {
			out = append(out, span{" ", plain}, span{dest, dim})
		}
		return out, n
	case rest[0] == '<':
		u, _, ok := strings.Cut(rest[1:], ">")
		if !ok || strings.ContainsAny(u, " <") || address(u) == "" && !strings.HasPrefix(u, "mailto:") {
			return nil, 0
		}
		return []span{{u, linkText}}, len(u) + 2
	case !inWord:
		if u := address(rest); u != "" {
			return []span{{u, linkText}}, len(u)
		}
	}
	return nil, 0
}

// labeled reads the [text](address) that s starts with.
func labeled(s string) (label, dest string, n int) {
	end := closing(s, '[', ']')
	if end <= 1 || !strings.HasPrefix(s[end+1:], "(") {
		return "", "", 0
	}
	last := closing(s[end+1:], '(', ')')
	if last < 0 {
		return "", "", 0
	}
	dest, title, _ := strings.Cut(strings.TrimSpace(s[end+2:end+1+last]), " ")
	if dest == "" || title != "" && !strings.ContainsAny(title[:1], `"'`) {
		return "", "", 0
	}
	return s[1:end], strings.TrimSuffix(strings.TrimPrefix(dest, "<"), ">"), end + last + 2
}

// closing is where what s starts with is closed, -1 if it is not.
func closing(s string, open, shut byte) int {
	deep := 0
	for i := range len(s) {
		switch s[i] {
		case open:
			deep++
		case shut:
			if deep--; deep == 0 {
				return i
			}
		}
	}
	return -1
}

// address is the web address that s starts with, without the punctuation that
// follows it, "" if it starts with none.
func address(s string) string {
	scheme := ""
	for _, p := range []string{"http://", "https://"} {
		if strings.HasPrefix(s, p) {
			scheme = p
		}
	}
	if scheme == "" {
		return ""
	}
	if end := strings.IndexAny(s, " \t<>\"`|"); end >= 0 {
		s = s[:end]
	}
	for len(s) > len(scheme) {
		switch last := s[len(s)-1]; {
		case strings.IndexByte(".,;:!?'*_~", last) >= 0,
			last == ')' && strings.Count(s, "(") < strings.Count(s, ")"),
			last == ']' && strings.Count(s, "[") < strings.Count(s, "]"),
			last == '}' && strings.Count(s, "{") < strings.Count(s, "}"):
			s = s[:len(s)-1]
		default:
			return s
		}
	}
	return ""
}
