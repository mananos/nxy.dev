package runner

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/pricing"
)

// Kind classifies why a claude -p run failed.
type Kind int

const (
	NoClaude Kind = iota
	NoLogin
	NoQuota
	Timeout
	Canceled
	Other
)

func (k Kind) String() string {
	return [...]string{"no claude", "no login", "no quota", "timeout", "canceled", "other"}[k]
}

// Error is a failed run with its kind.
type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string {
	if e.Msg == "" {
		return "claude -p: " + e.Kind.String()
	}
	return "claude -p: " + e.Kind.String() + ": " + e.Msg
}

// Result is what a successful run returned.
type Result struct {
	Text  string
	Model string // the model that really answered, "" if unknown
	Turns int
	Usage pricing.Usage
	// UsageKnown is false when claude reported no usage: the cost is unknown, not zero.
	UsageKnown bool
}

type rawResult struct {
	Type       string                     `json:"type"`
	IsError    bool                       `json:"is_error"`
	Result     string                     `json:"result"`
	NumTurns   int                        `json:"num_turns"`
	Usage      map[string]any             `json:"usage"`
	ModelUsage map[string]json.RawMessage `json:"modelUsage"`
}

// parse reads the stdout of claude -p --output-format json.
func parse(stdout string) (Result, rawResult, bool) {
	var raw rawResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &raw); err != nil {
		return Result{}, raw, false
	}
	res := Result{Text: raw.Result, Turns: raw.NumTurns}
	if len(raw.Usage) > 0 {
		res.Usage = pricing.ToUsage(raw.Usage)
		res.UsageKnown = true
	}
	if len(raw.ModelUsage) > 0 {
		names := make([]string, 0, len(raw.ModelUsage))
		for k := range raw.ModelUsage {
			names = append(names, k)
		}
		sort.Strings(names)
		res.Model = names[0]
	}
	return res, raw, true
}

// classify maps the text claude printed to a failure kind.
func classify(text string) Kind {
	l := strings.ToLower(text)
	switch {
	case strings.Contains(l, "not logged in"), strings.Contains(l, "/login"), strings.Contains(l, "invalid api key"), strings.Contains(l, "authentication"):
		return NoLogin
	case strings.Contains(l, "context limit"):
		return Other
	case strings.Contains(l, "usage limit"), strings.Contains(l, "rate limit"), strings.Contains(l, "quota"), strings.Contains(l, "limit reached"),
		strings.Contains(l, "hit your"), strings.Contains(l, "out of usage"), strings.Contains(l, "out of extra usage"),
		strings.Contains(l, "usage credits"), strings.Contains(l, "credit balance is too low"):
		return NoQuota
	}
	return Other
}
