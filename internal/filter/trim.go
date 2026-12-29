package filter

import (
	"fmt"
	"regexp"
	"strings"
)

// Trimmed is what the model reads of the output of a command. Total and Read
// count lines of the output; the marks of the gaps are not among them.
type Trimmed struct {
	Text  string
	Total int
	Read  int
	// Shown are the lines that tell the most, three at most.
	Shown []string
}

const (
	trimOverLines = 60   // an output is left alone up to this many lines
	trimOverBytes = 6000 // and this size
	tailLines     = 20
	tailBytes     = 4000
	tailAtLeast   = 3
	contextBefore = 2
	contextAfter  = 2
	// followMax is how far the indented lines under an error are followed, and
	// traceMax how far a panic or a traceback is.
	followMax = 20
	traceMax  = 30
	// contextErrors is how many errors keep their surroundings. The ones after
	// them keep only the indented lines under them, which are their details: a
	// limit never takes an error out.
	contextErrors = 20
	shownMax      = 3
)

var (
	ansiRe = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-_]`)
	// progressRe is a line that only says how far something got.
	progressRe = regexp.MustCompile(`^(?:\[INFO\] )?(?:Download(?:ing|ed) from \S+: |Progress \(\d+\): )` +
		`|^\s*\d{1,3}%\s*(?:[|\[=#]|$)|^\s*(?:fetch|Receiving objects:|Resolving deltas:)\s+\d{1,3}%` +
		`|^\s*[\x{2800}-\x{28ff}][\s\x{2800}-\x{28ff}]*$`)
	// passingRe is a line about what went well, whatever words its name has.
	passingRe = regexp.MustCompile(`^\s*(?:--- PASS:|=== (?:RUN|PAUSE|CONT|NAME)|✓|✔|√)|^test .+ \.\.\. (?:ok|ignored)$|^ok\s` +
		`|^\s*ok \d+\b|\sPASSED(?:\s+\[[ \d]+%\])?\s*$|^\s*(?:Compiling|Downloading|Downloaded|Checking|Fresh)\s+\S+ v\d`)
	noneFailedRe = regexp.MustCompile(`(?i)\b(?:0|no) (?:errors?|failed|failures?)\b|\b(?:errors?|failures?|failed):\s*0\b`)
	errorRe      = regexp.MustCompile(`(?i)\b(?:errors?|fail(?:s|ed|ure|ures)?|fatal|panic(?:ked)?|exception|traceback|denied|refused` +
		`|undefined|undeclared|cannot|can't|could not|couldn't|unable to|not found|no such|timed out|segmentation fault` +
		`|core dumped|aborted|unresolved|invalid|missing)\b|\berr!|^\* What went wrong|[✗✕✖●]|^\s*×\s`)
	// errorCaseRe are the signs of an error that depend on the case of the letters.
	errorCaseRe = regexp.MustCompile(`\w(?:Error|Exception)\b|^E\s{2,}|^e: |^\s*Caused by:|^_{3,} \S.* _{3,}\s*$`)
	// placeRe is a diagnostic that names no error: file, line and message.
	placeRe = regexp.MustCompile(`^(?:[A-Za-z]:)?[\w./\\-]+\.\w+(?::\d+|\(\d+(?:,\d+)?\))(?::\d+)?:\s|^\s+\S+_test\.go:\d+:\s`)
	// notOkRe is a failure of TAP, unless directiveRe says it is expected.
	notOkRe     = regexp.MustCompile(`^\s*not ok\b`)
	directiveRe = regexp.MustCompile(`(?i)#\s*(?:todo|skip)`)
	traceRe     = regexp.MustCompile(`^\s*(?:panic:|Traceback \(most recent)`)
	pipeRe      = regexp.MustCompile(`^\s*\d*\s*\||^\s*-->`)
	exitingRe   = regexp.MustCompile(`^(?:Command exited with code -?\d+|exit status \d+|Command (?:aborted|timed out).*)$`)
)

type outputLine struct {
	text     string
	progress bool
	failure  bool
	repeated bool // the block of this error is that of an earlier one
}

// cleanLine takes the colors out and, of what was written over itself, leaves
// the errors and what was written last.
func cleanLine(raw string) string {
	raw = ansiRe.ReplaceAllString(strings.TrimRight(raw, "\r"), "")
	if !strings.Contains(raw, "\r") {
		return raw
	}
	parts := strings.Split(raw, "\r")
	var kept []string
	for i, p := range parts {
		if jsTrim(p) != "" && (i == len(parts)-1 || saysError(p)) {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " ")
}

// saysError tells whether the words of a line report something that went wrong.
func saysError(text string) bool {
	if notOkRe.MatchString(text) {
		return !directiveRe.MatchString(text)
	}
	if passingRe.MatchString(text) {
		return false
	}
	text = noneFailedRe.ReplaceAllString(text, "")
	return errorRe.MatchString(text) || errorCaseRe.MatchString(text)
}

func outputLines(output string) []outputLine {
	output = strings.TrimRight(output, "\r\n")
	if output == "" {
		return nil
	}
	raw := strings.Split(output, "\n")
	lines := make([]outputLine, len(raw))
	for i, r := range raw {
		text := cleanLine(r)
		lines[i] = outputLine{text: text, progress: progressRe.MatchString(text)}
	}
	// What a test that passed logged is indented above its result.
	logged := make([]bool, len(lines))
	for i := range lines {
		if !strings.HasPrefix(jsTrim(lines[i].text), "--- PASS:") {
			continue
		}
		for j := i - 1; j >= 0 && indented(lines[j].text); j-- {
			logged[j] = true
		}
	}
	for i := range lines {
		l := &lines[i]
		if l.progress || exitingRe.MatchString(l.text) {
			continue
		}
		l.failure = saysError(l.text) ||
			!logged[i] && placeRe.MatchString(l.text) && !strings.Contains(strings.ToLower(l.text), "warning")
	}
	return lines
}

func indented(text string) bool { return strings.HasPrefix(text, " ") || strings.HasPrefix(text, "\t") }

// continues tells whether a line still belongs to the error above it.
func continues(lines []outputLine, i int) bool {
	for ; i < len(lines); i++ {
		text := lines[i].text
		if jsTrim(text) == "" {
			continue
		}
		return !passingRe.MatchString(text) && (indented(text) || pipeRe.MatchString(text))
	}
	return false
}

// block is what is kept for the error of line i: from one line to another.
func block(lines []outputLine, i int, surrounded bool) (from, to int) {
	from, to = i, i
	follow := followMax
	if surrounded {
		from, to = max(0, i-contextBefore), i+contextAfter
	}
	if notOkRe.MatchString(lines[i].text) {
		follow = traceMax
	}
	if traceRe.MatchString(lines[i].text) {
		// every frame of a traceback is indented, however many
		to, follow = i+traceMax, len(lines)
	}
	to = min(to, len(lines)-1)
	for j := to + 1; j <= i+follow && j < len(lines) && continues(lines, j); j++ {
		to = j
	}
	return from, to
}

// keepErrors marks every error with its block. An error whose whole block says
// what that of an earlier one said is not marked, and is counted on that one:
// times has, by its line, how many of each there were.
func keepErrors(lines []outputLine, keep []bool) (first []int, times map[int]int) {
	times = map[int]int{}
	// by everything a block says, and by each shorter end of it, which the end of
	// the output leaves
	seen := map[string]int{}
	for i := range lines {
		if !lines[i].failure {
			continue
		}
		from, to := block(lines, i, len(first) < contextErrors)
		var said strings.Builder
		for j := from; j <= to; j++ {
			said.WriteString(jsTrimEnd(lines[j].text))
			said.WriteByte('\n')
			if j == i {
				said.WriteByte(0) // where the error is
			}
		}
		key := said.String()
		if original, ok := seen[key]; ok {
			times[original]++
			lines[i].repeated = true
			continue
		}
		first = append(first, i)
		times[i] = 1
		at := strings.IndexByte(key, 0) + 1
		for end := at; ; {
			seen[key[:end]] = i
			next := strings.IndexByte(key[end:], '\n')
			if next < 0 {
				break
			}
			end += next + 1
		}
		for j := from; j <= to; j++ {
			keep[j] = true
		}
	}
	return first, times
}

func keepTail(lines []outputLine, keep []bool) {
	count, size := 0, 0
	for i := len(lines) - 1; i >= 0 && count < tailLines; i-- {
		if lines[i].progress || lines[i].repeated {
			continue
		}
		size += len(lines[i].text) + 1
		if size > tailBytes && count >= tailAtLeast {
			return
		}
		keep[i] = true
		count++
	}
}

// Trim leaves of a long output the errors with their context and the end, and
// marks each gap with gap, which says how many lines are missing. When in doubt
// the output is whole: it is short, the command is not known to make noise, it failed
// with no error to recognize, or trimming would save next to nothing.
func Trim(command, output string, failed bool, gap func(missing int) string) Trimmed {
	return TrimTo(command, output, failed, 0, gap)
}

// TrimTo is Trim with a text of about `most` bytes, if it is not 0: when what
// would be left is longer, its beginning and its end are what stays, with the
// gap in the middle marked as the others. The output of a command that is not
// known to make noise is whole however long.
func TrimTo(command, output string, failed bool, most int, gap func(missing int) string) Trimmed {
	lines := outputLines(output)
	keep := make([]bool, len(lines))
	errors, times := keepErrors(lines, keep)
	whole := Trimmed{Text: output, Total: len(lines), Read: len(lines), Shown: shownLines(lines, errors)}
	unknown := failed && len(errors) == 0
	if len(lines) <= trimOverLines && len(output) <= trimOverBytes ||
		!MakesNoise(command) || unknown && (most == 0 || len(output) <= most) {
		return whole
	}
	if unknown {
		for i := range keep {
			keep[i] = true
		}
	}
	keepTail(lines, keep)
	for i := range lines {
		if lines[i].progress {
			keep[i] = false
		}
	}
	// A mark in place of a single line saves nothing.
	for i := range lines {
		if !keep[i] && !lines[i].progress && !lines[i].repeated &&
			(i == 0 || keep[i-1]) && (i == len(lines)-1 || keep[i+1]) {
			keep[i] = true
		}
	}

	text, read := leftOf(lines, keep, times, gap)
	if len(text)*4 > len(output)*3 {
		if most == 0 || len(output) <= most {
			return whole
		}
		for i := range lines {
			keep[i] = !lines[i].progress
		}
		text, times = output, nil
	}
	if most > 0 && len(text) > most {
		keepEnds(lines, keep, most)
		text, read = leftOf(lines, keep, times, gap)
	}
	return Trimmed{Text: text, Total: len(lines), Read: read, Shown: whole.Shown}
}

// leftOf is the text of the lines that are kept, with the gaps marked and how
// many times each error came, and how many lines they are.
func leftOf(lines []outputLine, keep []bool, times map[int]int, gap func(missing int) string) (string, int) {
	var out []string
	read, missing := 0, 0
	flush := func() {
		if missing > 0 {
			out = append(out, gap(missing))
			missing = 0
		}
	}
	for i, l := range lines {
		if !keep[i] {
			missing++
			continue
		}
		flush()
		text := l.text
		if n := times[i]; n > 1 {
			text = fmt.Sprintf("%s (×%d)", jsTrimEnd(text), n)
		}
		out = append(out, text)
		read++
	}
	flush()

	return strings.Join(out, "\n"), read
}

// keepEnds leaves, of the lines that are kept, the first ones and the last ones
// that add up to most bytes. The beginning gets more: the first error is often
// the cause of the rest.
func keepEnds(lines []outputLine, keep []bool, most int) {
	first, size := 0, 0
	for ; first < len(lines); first++ {
		if keep[first] {
			if size += len(lines[first].text) + 1; size > most/4*3 {
				break
			}
		}
	}
	last := len(lines) - 1
	for size = 0; last >= first; last-- {
		if keep[last] {
			if size += len(lines[last].text) + 1; size > most/4 {
				break
			}
		}
	}
	for i := first; i <= last; i++ {
		keep[i] = false
	}
}

// shownLines are the first errors or, with none, the last lines.
func shownLines(lines []outputLine, errors []int) []string {
	var shown []string
	for _, i := range errors[:min(len(errors), shownMax)] {
		shown = append(shown, jsTrimEnd(lines[i].text))
	}
	if len(errors) > 0 {
		return shown
	}
	for i := len(lines) - 1; i >= 0 && len(shown) < shownMax; i-- {
		if !lines[i].progress && jsTrim(lines[i].text) != "" {
			shown = append([]string{jsTrimEnd(lines[i].text)}, shown...)
		}
	}
	return shown
}
