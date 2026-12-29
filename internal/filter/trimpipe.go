package filter

import "strings"

// pipeFilters are the filters of `rtk pipe` for each kind of command whose
// output rtk can cut.
var pipeFilters = map[string]string{
	"go-test": "go-test", "go-build": "go-build", "cargo-test": "cargo-test", "pytest": "pytest",
	"tsc": "tsc", "npx-tsc": "tsc", "vitest": "vitest", "npx-vitest": "vitest", "mypy": "mypy",
	"ctest": "ctest", "phpunit": "phpunit", "phpstan": "phpstan", "pest": "pest", "pint": "pint",
	"prettier": "prettier", "npx-prettier": "prettier",
}

// PipeFilter is the filter of `rtk pipe` for the output of a command, or ""
// with none: also when the command is not known to make noise, or mixes outputs
// of more than one kind.
func PipeFilter(command string) string {
	if !MakesNoise(command) {
		return ""
	}
	name := ""
	for _, line := range kindLines.Split(jsTrim(command), -1) {
		for _, segment := range SplitTopLevel(line) {
			segment = kindStripRtk.ReplaceAllString(segment, "${1}")
			if jsTrim(segment) == "" || isStateSegment(segment) {
				continue
			}
			kind := CommandKind(segment)
			one := pipeFilters[kind]
			// ruff has its subcommand in the words, not in the kind
			if words := jsFields(segment); kind == "ruff" && len(words) > 1 && (words[1] == "check" || words[1] == "format") {
				one = "ruff-" + words[1]
			}
			if one == "" || name != "" && one != name {
				return ""
			}
			name = one
		}
	}
	return name
}

// Long tells whether an output is long enough to be cut.
func Long(output string) bool {
	return len(output) > trimOverBytes || len(outputLines(output)) > trimOverLines
}

// Keeps tells whether other, a cut of output made by someone else, can stand in
// for it: output is long, it did not fail without an error to recognize, and
// every line that Trim keeps for an error, its details too, is in other as many
// times. Those of what went well can be missing.
func Keeps(output, other string, failed bool) bool {
	lines := outputLines(output)
	if !Long(output) || jsTrim(other) == "" {
		return false
	}
	has := map[string]int{}
	for _, line := range strings.Split(other, "\n") {
		has[jsTrim(cleanLine(line))]++
	}
	keep := make([]bool, len(lines))
	errors, _ := keepErrors(lines, keep)
	for i, l := range lines {
		text := jsTrim(l.text)
		if !keep[i] || text == "" || l.progress || passingRe.MatchString(l.text) {
			continue
		}
		if has[text]--; has[text] < 0 {
			return false
		}
	}
	return !failed || len(errors) > 0
}
