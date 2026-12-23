package pi

import (
	"bytes"
	"encoding/json"
)

// grants are the "yes, in this chat" of a Session. They live in memory, so they
// outlast a Pi that is launched again and not the Session.
type grants struct {
	all      bool // the Session was opened without asking
	edits    bool
	commands map[string]bool
	calls    map[string]bool // any other tool with its input
}

// allows reports whether that call was already allowed.
func (g *grants) allows(tool string, input json.RawMessage) bool {
	if g.all {
		return true
	}
	if editing(tool) {
		return g.edits
	}
	if command, ok := commandOf(tool, input); ok {
		return g.commands[command]
	}
	return g.calls[callKey(tool, input)]
}

// add remembers the yes to a call: an edit allows every edit, a command only
// that exact one, and any other tool only the same input.
func (g *grants) add(tool string, input json.RawMessage) {
	if editing(tool) {
		g.edits = true
		return
	}
	if command, ok := commandOf(tool, input); ok {
		g.commands = with(g.commands, command)
		return
	}
	g.calls = with(g.calls, callKey(tool, input))
}

func with(set map[string]bool, key string) map[string]bool {
	if set == nil {
		set = map[string]bool{}
	}
	set[key] = true
	return set
}

func editing(tool string) bool { return tool == "edit" || tool == "write" }

// commandOf is the command of a call to bash, as it is: not even spaces are
// taken off. Only the exact key counts: a struct would take "Command" too, which
// is not what runs.
func commandOf(tool string, input json.RawMessage) (string, bool) {
	var in map[string]json.RawMessage
	var command *string
	if tool != "bash" || json.Unmarshal(input, &in) != nil || json.Unmarshal(in["command"], &command) != nil || command == nil {
		return "", false
	}
	return *command, true
}

// callKey is the same for the same tool and input, however its keys are ordered.
func callKey(tool string, input json.RawMessage) string {
	d := json.NewDecoder(bytes.NewReader(input))
	d.UseNumber() // a float would join numbers that differ
	var v any
	if d.Decode(&v) == nil {
		if sorted, err := json.Marshal(v); err == nil {
			input = sorted
		}
	}
	return tool + "\x00" + string(input)
}
