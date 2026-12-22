package sessionlog

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/mananos/nxy.dev/v2/internal/pricing"
)

// maxSeen bounds the Seen map: the oldest keys are dropped past it.
const maxSeen = 256

// Seen is requestId -> largest output seen. It keeps insertion order when written as JSON (a JS
// object), because the bound drops the oldest keys and the statusline persists it. Integer-like
// keys are not reordered as JS would.
type Seen struct {
	keys []string
	m    map[string]float64
}

// Keys is the key order, oldest first.
func (s *Seen) Keys() []string { return append([]string{}, s.keys...) }

// Get returns the output seen for key.
func (s *Seen) Get(key string) (float64, bool) {
	v, ok := s.m[key]
	return v, ok
}

// Set stores v at key; a new key goes last.
func (s *Seen) Set(key string, v float64) {
	if s.m == nil {
		s.m = map[string]float64{}
	}
	if _, ok := s.m[key]; !ok {
		s.keys = append(s.keys, key)
	}
	s.m[key] = v
}

// Trim drops the oldest keys past the bound.
func (s *Seen) Trim() {
	if len(s.keys) <= maxSeen {
		return
	}
	drop := s.keys[:len(s.keys)-maxSeen]
	for _, k := range drop {
		delete(s.m, k)
	}
	s.keys = append([]string{}, s.keys[len(s.keys)-maxSeen:]...)
}

// MarshalJSON writes the object in insertion order.
func (s Seen) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range s.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		vj, err := json.Marshal(s.m[k])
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

// UnmarshalJSON reads an object keeping the key order of the text. null gives an empty map.
func (s *Seen) UnmarshalJSON(data []byte) error {
	*s = Seen{}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("seen: expected an object")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		var v float64
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.Set(kt.(string), v)
	}
	_, err = dec.Token()
	return err
}

// IncrementalState is what the statusline keeps between renders (JSON keys of the 1.x).
type IncrementalState struct {
	Offset         int64         `json:"offset"`  // bytes already folded
	Partial        string        `json:"partial"` // trailing incomplete line
	Seen           Seen          `json:"seen"`    // requestId -> largest output seen (bounded)
	Usage          pricing.Usage `json:"usage"`
	Usd            float64       `json:"usd"`        // priced part
	UsdUnknown     int           `json:"usdUnknown"` // calls without a price
	Model          *string       `json:"model"`
	Calls          int           `json:"calls"`
	Turns          int           `json:"turns"`          // human prompts seen (main transcript only)
	TurnUsd        float64       `json:"turnUsd"`        // USD of the current turn
	TurnUsdUnknown int           `json:"turnUsdUnknown"` // unpriced calls in the current turn
	LastTs         *int64        `json:"lastTs"`         // ms of the last API call seen
	TurnStartTs    *int64        `json:"turnStartTs"`    // ms of the prompt that opened the turn
	// UsdEstimated is last because the 1.x adds the key when it is first set, after the initial ones.
	UsdEstimated *int `json:"usdEstimated,omitempty"` // calls priced by family; absent until first set
}

// NewIncrementalState is a fresh state.
func NewIncrementalState() *IncrementalState {
	return &IncrementalState{Usage: pricing.EmptyUsage()}
}

// StartTurnAt applies the parent's turn (subagent transcripts): when it changed, the turn totals
// restart. nil leaves the state alone.
func (st *IncrementalState) StartTurnAt(since *int64) {
	if since == nil {
		return
	}
	if st.TurnStartTs == nil || *st.TurnStartTs != *since {
		v := *since
		st.TurnStartTs = &v
		st.TurnUsd = 0
		st.TurnUsdUnknown = 0
	}
}

// Rewind restarts the read when the file is now smaller than what was folded (it was rewritten).
func (st *IncrementalState) Rewind(size int64) {
	if size < st.Offset {
		st.Offset = 0
		st.Partial = ""
	}
}

// Agents is the per-subagent incremental state of a SessionCache, keyed by transcript file name.
// It keeps insertion order: the statusline sums the states in that order and float sums depend
// on it (a JS object keeps it too).
type Agents struct {
	keys []string
	m    map[string]*IncrementalState
}

// Keys is the key order, oldest first.
func (a *Agents) Keys() []string { return append([]string{}, a.keys...) }

// Len is the number of agents.
func (a *Agents) Len() int { return len(a.keys) }

// Get returns the state of name.
func (a *Agents) Get(name string) (*IncrementalState, bool) {
	st, ok := a.m[name]
	return st, ok
}

// Ensure returns the state of name, adding a fresh one (`cache.agents[n] ||= new`) when absent.
func (a *Agents) Ensure(name string) *IncrementalState {
	if st, ok := a.m[name]; ok {
		return st
	}
	if a.m == nil {
		a.m = map[string]*IncrementalState{}
	}
	st := NewIncrementalState()
	a.keys = append(a.keys, name)
	a.m[name] = st
	return st
}

// Each calls fn for every agent in order.
func (a *Agents) Each(fn func(name string, st *IncrementalState)) {
	for _, k := range a.keys {
		fn(k, a.m[k])
	}
}

// SessionCache is what the statusline persists per session: the main transcript's state and one
// per subagent. JSON is {"main": ..., "agents": {...}}, as the 1.x writes it.
type SessionCache struct {
	Main   *IncrementalState `json:"main"`
	Agents Agents            `json:"agents"`
}

// NewSessionCache is a fresh cache.
func NewSessionCache() SessionCache {
	return SessionCache{Main: NewIncrementalState()}
}

// MarshalJSON writes the agents object in insertion order.
func (a Agents) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range a.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kj, _ := json.Marshal(k)
		vj, err := json.Marshal(a.m[k])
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

// UnmarshalJSON reads an object keeping the key order of the text; every state starts from a
// fresh one, so fields an older version did not write keep their defaults. null gives no agents.
func (a *Agents) UnmarshalJSON(data []byte) error {
	*a = Agents{}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("agents: expected an object")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		st := NewIncrementalState()
		if err := dec.Decode(st); err != nil {
			return err
		}
		name := kt.(string)
		if _, dup := a.m[name]; dup {
			a.m[name] = st // a repeated key keeps its first position
			continue
		}
		if a.m == nil {
			a.m = map[string]*IncrementalState{}
		}
		a.keys = append(a.keys, name)
		a.m[name] = st
	}
	_, err = dec.Token()
	return err
}

// UnmarshalJSON fills the main state over a fresh one (as loadCache does at statusline.mjs:60).
func (c *SessionCache) UnmarshalJSON(data []byte) error {
	out := NewSessionCache()
	var raw struct {
		Main   json.RawMessage `json:"main"`
		Agents Agents          `json:"agents"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw.Main) > 0 && string(raw.Main) != "null" {
		if err := json.Unmarshal(raw.Main, out.Main); err != nil {
			return err
		}
	}
	out.Agents = raw.Agents
	*c = out
	return nil
}

// ParseSessionCache reads a saved cache; unreadable text gives a fresh cache (the 1.x "start fresh").
func ParseSessionCache(data []byte) SessionCache {
	var c SessionCache
	if err := json.Unmarshal(data, &c); err != nil {
		return NewSessionCache()
	}
	return c
}
