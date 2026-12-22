// Package sessionlog holds the host-neutral data of an agent session: what a transcript parser
// produces and what reports, views and the statusline consume. It does no I/O.
package sessionlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/mananos/nxy.dev/v2/internal/metrics"
)

// SessionRef is one session transcript found on disk.
type SessionRef struct {
	SessionID string  `json:"sessionId"`
	Path      string  `json:"path"`      // main transcript
	Project   string  `json:"project"`   // project slug
	AgentsDir string  `json:"agentsDir"` // <session>/subagents
	MtimeMs   float64 `json:"mtimeMs"`
	Size      int64   `json:"size"`
}

// Subagent is a subagent transcript of a session with its decoded .meta.json (nil when absent
// or malformed).
type Subagent struct {
	Path    string `json:"path"`
	AgentID string `json:"agentId"`
	Meta    any    `json:"meta"`
}

// SessionOpts are the options of a session parse. Nil pointers mean the 1.x defaults
// (subagents included, cache-break threshold 100000 uncached tokens).
type SessionOpts struct {
	IncludeSubagents    *bool    `json:"includeSubagents"`
	Since               int64    `json:"since"`
	CacheBreakThreshold *float64 `json:"cacheBreakThreshold"`
	Timing              bool     `json:"timing"`
}

// OrderedMap is a string-keyed object that keeps insertion order when written as JSON (a JS
// object). Integer-like keys are not reordered as JS would.
type OrderedMap[V any] struct {
	Keys   []string
	Values map[string]V
}

// Set stores v at k; a new key goes last.
func (o *OrderedMap[V]) Set(k string, v V) {
	if o.Values == nil {
		o.Values = map[string]V{}
	}
	if _, ok := o.Values[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	o.Values[k] = v
}

// MarshalJSON writes the object in insertion order.
func (o OrderedMap[V]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.Keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		vj, err := json.Marshal(o.Values[k])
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

// UnmarshalJSON reads an object keeping the order of its keys; an empty object leaves nil.
func (o *OrderedMap[V]) UnmarshalJSON(data []byte) error {
	*o = OrderedMap[V]{}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return errors.New("sessionlog: expected a JSON object")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		var v V
		if err := dec.Decode(&v); err != nil {
			return err
		}
		o.Set(kt.(string), v)
	}
	_, err = dec.Token()
	return err
}

// AgentTypeBucket is the finished bucket of one agent type plus how many agents ran.
type AgentTypeBucket struct {
	metrics.Finished
	Agents int `json:"agents"`
}

// MarshalJSON writes the 1.x key order: "agents" sits between contextPeak and usdPartial.
func (t AgentTypeBucket) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(t.Finished)
	if err != nil {
		return nil, err
	}
	const at = `,"usdPartial":`
	i := bytes.Index(raw, []byte(at))
	if i < 0 {
		return nil, errors.New("sessionlog: unexpected bucket JSON")
	}
	out := append([]byte{}, raw[:i]...)
	out = append(out, `,"agents":`...)
	out = strconv.AppendInt(out, int64(t.Agents), 10)
	return append(out, raw[i:]...), nil
}

// Agent is one subagent run of the session.
type Agent struct {
	AgentID     string `json:"agentId"`
	AgentType   string `json:"agentType"`
	Description any    `json:"description"`
	Model       any    `json:"model"`
	metrics.Finished
	DurationMs *int64          `json:"durationMs"`
	Timing     *metrics.Timing `json:"timing,omitempty"`
}

// SessionTools merges the tool activity of the main thread and its subagents.
type SessionTools struct {
	Calls           OrderedMap[int] `json:"calls"` // tool name -> uses, in first-use order
	FilesRead       []string        `json:"filesRead"`
	FilesEdited     []string        `json:"filesEdited"`
	FilesEditedMain []string        `json:"filesEditedMain"` // what the main agent wrote itself
	Bash            Bash            `json:"bash"`
}

// Session is everything nxy knows about one session (keys of the 1.x parseSession).
type Session struct {
	SessionID     string                       `json:"sessionId"`
	Project       string                       `json:"project"`
	Cwd           any                          `json:"cwd"`
	Version       any                          `json:"version"`
	GitBranch     any                          `json:"gitBranch"`
	FirstTs       *int64                       `json:"firstTs"`
	LastTs        *int64                       `json:"lastTs"`
	WallMs        int64                        `json:"wallMs"`
	ActiveMs      int64                        `json:"activeMs"`
	Turns         int                          `json:"turns"`
	Prompts       []Prompt                     `json:"prompts"`
	Usage         metrics.Finished             `json:"usage"`
	Main          metrics.Finished             `json:"main"`
	Subagents     metrics.Finished             `json:"subagents"`
	ByModel       OrderedMap[metrics.Finished] `json:"byModel"`
	ByAgentType   OrderedMap[AgentTypeBucket]  `json:"byAgentType"`
	BySkill       OrderedMap[metrics.Finished] `json:"bySkill"`
	Agents        []Agent                      `json:"agents"`
	Tools         SessionTools                 `json:"tools"`
	CacheBreaks   []metrics.Break              `json:"cacheBreaks"`
	TTLWhatIf     metrics.TTLWhatIf            `json:"ttlWhatIf"`
	UnknownModels []string                     `json:"unknownModels"`
	AgentTiming   *metrics.TimingSummary       `json:"agentTiming,omitempty"`
}
