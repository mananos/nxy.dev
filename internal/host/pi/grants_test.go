package pi

import (
	"encoding/json"
	"testing"
)

func TestGrants(t *testing.T) {
	type call struct{ tool, input string }
	edit := call{"edit", `{"path":"a.go","oldText":"a","newText":"b"}`}
	write := call{"write", `{"path":"b.go","content":"x"}`}
	command := call{"bash", `{"command":"go test ./..."}`}
	other := call{"web", `{"url":"a","depth":1}`}

	tests := []struct {
		name    string
		granted call
		asked   call
		want    bool
	}{
		{"an edit allows another one, of another file", edit, write, true},
		{"a write allows edits", write, edit, true},
		{"the same command", command, command, true},
		{"the same command with another timeout", command, call{"bash", `{"command":"go test ./...","timeout":5}`}, true},
		{"a command with one more space", command, call{"bash", `{"command":"go test ./... "}`}, false},
		{"a command with something added", command, call{"bash", `{"command":"go test ./... && rm -rf ."}`}, false},
		{"another command behind a key that only looks like it", call{"bash", `{"command":"ls"}`}, call{"bash", `{"command":"rm -rf x","Command":"ls"}`}, false},
		{"an edit does not allow commands", edit, command, false},
		{"a command does not allow edits", command, edit, false},
		{"another tool with the same input, in any order", other, call{"web", `{"depth":1,"url":"a"}`}, true},
		{"another tool with another input", other, call{"web", `{"url":"a","depth":2}`}, false},
		{"the same input of another tool", other, call{"mail", other.input}, false},
		{"numbers that a float would join", call{"web", `{"n":9007199254740992}`}, call{"web", `{"n":9007199254740993}`}, false},
		{"a command that is not a text", call{"bash", `{}`}, call{"bash", `{"command":1}`}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var g grants
			if g.allows(tt.granted.tool, json.RawMessage(tt.granted.input)) {
				t.Fatal("allowed before any grant")
			}
			g.add(tt.granted.tool, json.RawMessage(tt.granted.input))
			if got := g.allows(tt.asked.tool, json.RawMessage(tt.asked.input)); got != tt.want {
				t.Errorf("allows(%s %s) = %v, want %v", tt.asked.tool, tt.asked.input, got, tt.want)
			}
		})
	}
}
