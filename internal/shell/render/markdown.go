package render

import (
	"regexp"
	"strings"
)

var (
	heading = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	bullet  = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	number  = regexp.MustCompile(`^(\s*\d{1,9}[.)]\s+)(.*)$`)
	fence   = regexp.MustCompile("^\\s*(```|~~~)")
)

// markdown draws headings, lists, code and emphasis of a clean text. It reads a
// line at a time, so a line does not change what was drawn of those before it,
// and what is still half written is shown as it is.
func markdown(s string) []line { return markdownFrom(s, new(string)) }

// markdownFrom is markdown of what follows other lines: open is the fence of the
// block of code they left open, and is left as these lines leave it.
func markdownFrom(s string, open *string) []line {
	var out []line
	fenced := *open
	for _, l := range strings.Split(s, "\n") {
		if m := fence.FindStringSubmatch(l); m != nil && (fenced == "" || fenced == m[1]) {
			if fenced == "" {
				fenced = m[1]
			} else {
				fenced = ""
			}
			continue
		}
		if fenced != "" {
			out = append(out, line{spans: []span{{"  ", plain}, {l, code}}, hang: 2, lead: 2})
			continue
		}
		if m := heading.FindStringSubmatch(l); m != nil {
			out = append(out, text(m[1], bold))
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
	*open = fenced
	return out
}

var marks = []struct {
	mark  string
	style style
}{{"`", code}, {"**", bold}, {"*", italic}}

// inline splits a line by its emphasis. A mark that is not closed is text.
func inline(s string) []span {
	var out []span
	from := 0
	for i := 0; i < len(s); i++ {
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
			out = append(out, span{s[from:i], plain}, span{s[start : start+n], m.style})
			from = start + n + len(m.mark)
			i = from - 1
			break
		}
	}
	return append(out, span{s[from:], plain})
}
