package filter

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// keyMark is what stands where a key was.
const keyMark = "[key hidden]"

// shortestKnown is the length from which a known value is looked for: a shorter
// one is in too many texts.
const shortestKnown = 6

// boundary is what may be before a key: no letter nor digit, or the escape of a
// line or a tab of a JSON string.
const boundary = `(?:^|[^A-Za-z0-9]|\\+[nrt])`

var (
	// a key without its end is hidden up to the end of the text
	privateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|$)`)
	// sk- also starts common words: one without a digit is not a key
	skKey       = regexp.MustCompile(boundary + `(sk-[A-Za-z0-9_-]{16,})`)
	providerKey = regexp.MustCompile(boundary + `(gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{16,}|(?:AKIA|ASIA)[A-Z0-9]{16}|AIza[A-Za-z0-9_-]{30,}|xox[abeoprs]-[A-Za-z0-9-]{10,}|(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}|npm_[A-Za-z0-9]{30,}|hf_[A-Za-z0-9]{30,}|pypi-[A-Za-z0-9_-]{30,})`)
	webToken    = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]*`)
	authorized  = regexp.MustCompile(`(?i)` + boundary + `(bearer|basic)(?:\s|\\+[nrt])+([A-Za-z0-9._~+/=-]{8,})`)
	urlPassword = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@"'\\]*:([^/\s"'\\]+)@`)

	// a name of a key, the quote that closes it and what parts it from its value;
	// spaces alone only do after an option
	named = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:password|passwd|passphrase|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|secret[_-]?key|credentials?))` +
		`(?:\\*["'\x60])?\]?` +
		`([ \t]*(?::=|==|!=|=>|=)[ \t]*|[ \t]*:(?:\s|\\+[nrt])*|[ \t]+)`)
	openQuote = regexp.MustCompile("^(\\\\*)([\"'`])")
	bareValue = regexp.MustCompile("^[^\\s\"'`,;&|<>{}]+")
	escapeCut = regexp.MustCompile(`\\[nrt"']`)
	// what stands for a value that is elsewhere, or for none
	reference  = regexp.MustCompile(`^(\$\{[^}]*\}|\$[A-Za-z_]\w*|\$\(.*\)|\$\{\{.*\}\}|%\w+%|\{\{.*\}\}|<.*>|\*+|\.+|[xX]{3,}|[A-Z]+(_[A-Z0-9]+)+)$`)
	memberPath = regexp.MustCompile(`^[A-Za-z_]\w*(\.[A-Za-z_]\w*)+$`)
	word       = regexp.MustCompile(`^[A-Za-z_]+$`)
	number     = regexp.MustCompile(`^[0-9.]+$`)

	// a line that goes on in the next one, as written or inside a JSON string
	continuation = regexp.MustCompile(`\\\r?\n|\\\\(?:\\r)?\\n`)

	// words that are no value: literals and types of code
	noValue = []string{"nil", "null", "none", "true", "false", "undefined"}
	types   = []string{"str", "string", "bytes", "int", "number", "boolean", "bool", "any", "object", "secretstr"}
)

// span is a piece of a text, from its start to before its end.
type span struct{ start, end int }

// HideKeys gives the text with every key in it hidden, and whether there was
// some. Known are values that are keys whatever their form. It takes for a key
// what only looks like one: hiding too much is the safe mistake.
func HideKeys(text string, known []string) (string, bool) {
	spans := keysIn(text, known)

	// once more with the lines joined, for the keys that are split
	if cuts := continuation.FindAllStringIndex(text, -1); cuts != nil {
		var joined strings.Builder
		var from []int // where each byte of the joined text is in the other
		last := 0
		for _, cut := range append(cuts, []int{len(text), len(text)}) {
			joined.WriteString(text[last:cut[0]])
			for i := last; i < cut[0]; i++ {
				from = append(from, i)
			}
			last = cut[1]
		}
		for _, s := range keysIn(joined.String(), known) {
			spans = append(spans, span{from[s.start], from[s.end-1] + 1})
		}
	}
	if len(spans) == 0 {
		return text, false
	}

	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var out strings.Builder
	done := 0
	for i := 0; i < len(spans); {
		s := spans[i]
		for i++; i < len(spans) && spans[i].start <= s.end; i++ {
			s.end = max(s.end, spans[i].end)
		}
		out.WriteString(text[done:s.start])
		out.WriteString(keyMark)
		done = s.end
	}
	out.WriteString(text[done:])
	return out.String(), true
}

// keysIn are the places of the text where there is a key.
func keysIn(text string, known []string) (spans []span) {
	add := func(start, end int) { spans = append(spans, span{start, end}) }

	for _, value := range known {
		if len(value) < shortestKnown {
			continue
		}
		// as it is, and as it travels inside one JSON string or two
		for range 3 {
			for at := 0; ; {
				i := strings.Index(text[at:], value)
				if i < 0 {
					break
				}
				add(at+i, at+i+len(value))
				at += i + len(value)
			}
			quoted, _ := json.Marshal(value) // a string always can
			value = string(quoted[1 : len(quoted)-1])
		}
	}
	for _, m := range privateKey.FindAllStringIndex(text, -1) {
		add(m[0], m[1])
	}
	for _, m := range skKey.FindAllStringSubmatchIndex(text, -1) {
		if strings.ContainsAny(text[m[2]:m[3]], "0123456789") {
			add(m[2], m[3])
		}
	}
	for _, m := range providerKey.FindAllStringSubmatchIndex(text, -1) {
		add(m[2], m[3])
	}
	for _, m := range webToken.FindAllStringIndex(text, -1) {
		add(m[0], m[1])
	}
	for _, m := range authorized.FindAllStringSubmatchIndex(text, -1) {
		value := text[m[4]:m[5]]
		long := strings.EqualFold(text[m[2]:m[3]], "bearer") && len(value) >= 20
		if long || strings.ContainsAny(value, "0123456789=") {
			add(m[4], m[5])
		}
	}
	for _, m := range urlPassword.FindAllStringSubmatchIndex(text, -1) {
		if !strings.ContainsAny(text[m[2]:m[2]+1], "${<") {
			add(m[2], m[3])
		}
	}
	for _, m := range named.FindAllStringSubmatchIndex(text, -1) {
		if s, ok := namedValue(text, m); ok {
			add(s.start, s.end)
		}
	}
	return spans
}

// namedValue is the value of a name of a key, if it is one that is written
// there. The match is one of named.
func namedValue(text string, m []int) (span, bool) {
	name, sep := text[m[2]:m[3]], text[m[4]:m[5]]
	// the letter of an escaped line is not of the name
	if m[2] > 0 && text[m[2]-1] == '\\' && strings.ContainsRune("nrt", rune(name[0])) {
		name = name[1:]
	}
	name = strings.ToLower(name)
	option := strings.HasPrefix(name, "--")
	if strings.Trim(sep, " \t") == "" && !option || name == "pwd" || name == "oldpwd" {
		return span{}, false
	}
	rest := text[m[5]:]

	if open := openQuote.FindStringSubmatch(rest); open != nil {
		start := len(open[0])
		end := closing(rest, start, open[2][0], len(open[1]))
		value := strings.TrimRight(rest[start:end], `\`)
		if len(value) < 4 || reference.MatchString(value) {
			return span{}, false
		}
		return span{m[5] + start, m[5] + start + len(value)}, true
	}

	value := bareValue.FindString(rest)
	if cut := escapeCut.FindStringIndex(value); cut != nil {
		value = value[:cut[0]]
	}
	after := rest[len(value):]
	if strings.ContainsAny(value, "([") || strings.HasPrefix(value, "$") {
		return span{}, false
	}
	value = strings.TrimRight(value, `)\`)
	lower := strings.ToLower(value)
	switch {
	case len(value) < 4, reference.MatchString(value) && !strings.Contains(value, "_"),
		memberPath.MatchString(value), slices.Contains(noValue, lower),
		number.MatchString(value) && strings.HasSuffix(name, "token"):
		return span{}, false
	}
	if option || sep == "=" {
		// an argument that is given the variable of its own name
		if lower == strings.TrimLeft(name, "-") || option && strings.HasPrefix(value, "-") {
			return span{}, false
		}
	} else if strings.HasSuffix(value, ":") {
		return span{}, false
	} else if word.MatchString(value) {
		// spaced, a word is code; alone in its line after a name it is YAML
		yaml := strings.TrimLeft(sep, " \t")[0] == ':' && !strings.HasPrefix(sep, ":=") &&
			startsLine(text[:m[2]]) && endsLine(after) &&
			lower != name && !slices.Contains(types, lower)
		if !yaml {
			return span{}, false
		}
	}
	return span{m[5], m[5] + len(value)}, true
}

// closing is where the quote that was opened after that many backslashes closes,
// or where its line ends.
func closing(text string, start int, quote byte, depth int) int {
	slashes := 0
	for i := start; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\n' || c == '\r':
			return i
		case c == quote && slashes <= depth:
			return i
		case c == '\\':
			slashes++
		default:
			slashes = 0
		}
	}
	return len(text)
}

func startsLine(before string) bool {
	before = strings.TrimRight(before, " \t-")
	return before == "" || strings.HasSuffix(before, "\n") || strings.HasSuffix(before, `\n`)
}

func endsLine(after string) bool {
	after = strings.TrimLeft(after, " \t")
	return after == "" || strings.HasPrefix(after, "\n") || strings.HasPrefix(after, "\r") ||
		strings.HasPrefix(after, `\n`) || strings.HasPrefix(after, `\r`)
}
