package pi

import (
	"crypto/sha256"
	"regexp"
)

// stuckAfter is how many times a step ends the same way before the next try of
// it is asked about.
const stuckAfter = 3

// stuck counts the steps of a turn that repeat without getting anywhere. A step
// is a tool with its input. The zero value is ready.
type stuck struct {
	running map[string]string // those let run, by the id of their call
	steps   map[string]repeated
	last    string // the one that ended last
}

// repeated is how a step has been ending.
type repeated struct {
	result [sha256.Size]byte
	failed bool
	times  int
}

// start keeps a step that nxy let run.
func (t *stuck) start(p permissionRequest) {
	if p.Tool == "" {
		return
	}
	if t.running == nil {
		t.running = map[string]string{}
	}
	t.running[p.ID] = callKey(p.Tool, p.Input)
}

// drop forgets a call: Pi repeats their ids.
func (t *stuck) drop(id string) { delete(t.running, id) }

// end counts how a step ended. Failures add up with other steps in between, and
// what went well only in a row.
func (t *stuck) end(id string, failed bool, output string) {
	key, ok := t.running[id]
	if !ok {
		return
	}
	delete(t.running, id)
	now := repeated{result: sha256.Sum256([]byte(passing.ReplaceAllString(output, "·"))), failed: failed, times: 1}
	if was, ok := t.steps[key]; ok && was.result == now.result && was.failed == failed && (failed || t.last == key) {
		now.times = was.times + 1
	}
	if t.steps == nil {
		t.steps = map[string]repeated{}
	}
	t.steps[key], t.last = now, key
}

// repeating tells how the step asked for has been ending, if it is one more try
// of what gets nowhere.
func (t *stuck) repeating(p permissionRequest) (repeated, bool) {
	key := callKey(p.Tool, p.Input)
	r := t.steps[key]
	return r, r.times >= stuckAfter && (r.failed || t.last == key)
}

// forget starts the count of a step again.
func (t *stuck) forget(p permissionRequest) { delete(t.steps, callKey(p.Tool, p.Input)) }

// passing is what differs between two runs that did the same: dates, times, how
// long it took and the file where Pi leaves a long output.
var passing = regexp.MustCompile(`\d{4}[-/]\d{2}[-/]\d{2}([T ]\d{2}:\d{2}(:\d{2}([.,]\d+)?)?(Z|[+-]\d{2}:?\d{2})?)?` +
	`|\b\d{1,2}:\d{2}:\d{2}([.,]\d+)?` +
	`|\b(\d+h)?(\d+m)?\d+([.,]\d+)? ?(ns|\x{00b5}s|us|ms|s|secs?|seconds?|mins?|minutes?)\b` +
	`|pi-bash-[0-9a-f]+\.log`)
