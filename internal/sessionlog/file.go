package sessionlog

import (
	"bytes"
	"encoding/json"

	"github.com/mananos/nxy.dev/v2/internal/metrics"
)

// AgentLink is a subagent run the thread waited for.
type AgentLink struct {
	AgentType   string `json:"agentType"`
	Description any    `json:"description"`
	Model       any    `json:"model"`
	ToolUseID   string `json:"toolUseId"`
}

// AgentLinks is an agentId -> link map that keeps insertion order (a JS Map).
type AgentLinks struct {
	Keys  []string
	Links map[string]AgentLink
}

// Set stores l at id; a new id goes last. Links must not be nil.
func (a *AgentLinks) Set(id string, l AgentLink) {
	if _, ok := a.Links[id]; !ok {
		a.Keys = append(a.Keys, id)
	}
	a.Links[id] = l
}

// MarshalJSON writes an object in insertion order.
func (a AgentLinks) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range a.Keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		vj, err := json.Marshal(a.Links[k])
		if err != nil {
			return nil, err
		}
		b.Write(kj)
		b.WriteByte(':')
		b.Write(vj)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Bash is what the Bash tool results of a file add up to.
type Bash struct {
	Calls       int `json:"calls"`
	ResultLines int `json:"resultLines"`
	ResultChars int `json:"resultChars"`
	Interrupted int `json:"interrupted"`
}

// Tools is the tool activity of a file.
type Tools struct {
	Calls       OrderedMap[int] `json:"calls"` // tool name -> uses, in first-use order
	FilesRead   []string        `json:"filesRead"`
	FilesEdited []string        `json:"filesEdited"`
	Bash        Bash            `json:"bash"`
}

// Prompt is one human prompt of the main thread.
type Prompt struct {
	Key     string  `json:"key"`
	Ts      *int64  `json:"ts"`
	Text    string  `json:"text"`
	Command *string `json:"command"`
}

// Meta is what the first lines say about where the session ran.
type Meta struct {
	Cwd       any `json:"cwd"`
	Version   any `json:"version"`
	GitBranch any `json:"gitBranch"`
	Model     any `json:"model"`
}

// FileResult is what one transcript file holds.
type FileResult struct {
	Calls      []metrics.Call `json:"calls"`
	AgentLinks AgentLinks     `json:"agentLinks"`
	Tools      Tools          `json:"tools"`
	Prompts    []Prompt       `json:"prompts"`
	FirstTs    *int64         `json:"firstTs"`
	LastTs     *int64         `json:"lastTs"`
	ActiveMs   int64          `json:"activeMs"`
	Turns      int            `json:"turns"`
	Meta       Meta           `json:"meta"`
}
