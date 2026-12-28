package pi

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// grants are the "yes, in this chat" of a Session. They live in memory, so they
// outlast a Pi that is launched again and not the Session.
type grants struct {
	all      bool            // the Session was opened without asking
	dir      string          // the folder Pi works in
	edits    bool            // of what is in that folder
	files    map[string]bool // edited out of it, by their real path
	commands map[string]bool
	calls    map[string]bool // any other tool with its input
	sites    map[string]bool // whose pages are read, by their exact name
}

// reach is what a yes for the whole Session to one call covers.
type reach struct {
	covers chat.Covers
	key    string // of the file, the command or the call
	file   string // the real path of the file an edit changes
	sites  []string
}

// reach tells what a yes to that call would cover, as the files are now.
func (g *grants) reach(tool string, input json.RawMessage) reach {
	if editing(tool) {
		return g.editReach(input)
	}
	if command, ok := commandOf(tool, input); ok {
		return reach{covers: chat.CoversCommand, key: command}
	}
	return reach{covers: chat.CoversCall, key: callKey(tool, input)}
}

// editReach resolves the file of an edit. One that cannot be resolved is never
// taken as already allowed.
func (g *grants) editReach(input json.RawMessage) reach {
	once := reach{covers: chat.CoversOnce}
	raw, ok := fieldOf(input, "path")
	if !ok {
		return once
	}
	dir, err := chatDir(g.dir)
	if err != nil {
		return once
	}
	path, err := piPath(dir, raw)
	if err != nil {
		return once
	}
	file, err := realFile(path)
	if err != nil {
		return once
	}
	folder, err := realFile(dir)
	if err != nil {
		return once
	}
	if within(folder, file) {
		return reach{covers: chat.CoversProject, file: file}
	}
	return reach{covers: chat.CoversFile, key: pathKey(file), file: file}
}

// allows reports whether a call that reaches that far was already allowed.
func (g *grants) allows(r reach) bool { return g.all || g.covered(r) }

func (g *grants) covered(r reach) bool {
	switch r.covers {
	case chat.CoversProject:
		return g.edits
	case chat.CoversFile:
		return g.files[r.key]
	case chat.CoversCommand:
		return g.commands[r.key]
	case chat.CoversCall:
		return g.calls[r.key]
	case chat.CoversSite:
		return !slices.ContainsFunc(r.sites, func(site string) bool { return !g.sites[site] })
	}
	return false
}

// add remembers the yes to a call: an edit in the folder allows every edit in
// it, one out of it only that file, a command only that exact one, and any
// other tool only the same input.
func (g *grants) add(r reach) {
	switch r.covers {
	case chat.CoversProject:
		g.edits = true
	case chat.CoversFile:
		g.files = with(g.files, r.key)
	case chat.CoversCommand:
		g.commands = with(g.commands, r.key)
	case chat.CoversCall:
		g.calls = with(g.calls, r.key)
	case chat.CoversSite:
		for _, site := range r.sites {
			g.sites = with(g.sites, site)
		}
	}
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
	if tool != "bash" {
		return "", false
	}
	return fieldOf(input, "command")
}

// fieldOf is the text of that exact key of the input of a call.
func fieldOf(input json.RawMessage, key string) (string, bool) {
	var in map[string]json.RawMessage
	var text *string
	if json.Unmarshal(input, &in) != nil || json.Unmarshal(in[key], &text) != nil || text == nil {
		return "", false
	}
	return *text, true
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
