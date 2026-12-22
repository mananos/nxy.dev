package claudecode

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/app"
)

// The app sees neutral event and tool names; what goes back to Claude Code keeps its own.
func TestHostEventNamesRoundTrip(t *testing.T) {
	for _, c := range []struct{ host, neutral string }{
		{"Stop", app.EventTurnEnd},
		{"SubagentStop", app.EventAgentStop},
		{"PreToolUse", "PreToolUse"},
	} {
		ev, err := Decode(strings.NewReader(`{"hook_event_name":"` + c.host + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		if ev.Name != c.neutral {
			t.Errorf("%s decoded as %q, want %q", c.host, ev.Name, c.neutral)
		}
		if c.host == "PreToolUse" {
			continue
		}
		var b bytes.Buffer
		if err := Encode(&b, ev, app.HookResponse{Context: "x"}); err != nil {
			t.Fatal(err)
		}
		if want := `"hookEventName":"` + c.host + `"`; !strings.Contains(b.String(), want) {
			t.Errorf("%s encoded as %s, want %s", c.host, b.String(), want)
		}
	}
	ev, err := Decode(strings.NewReader(`{"hook_event_name":"PostToolUse","tool_name":"AskUserQuestion","tool_response":{"answers":{"q":"a"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Tool != app.ToolAskUser || ev.Answers["q"] != "a" {
		t.Errorf("tool %q answers %v, want %q with the answers", ev.Tool, ev.Answers, app.ToolAskUser)
	}
}

func TestDecodeRoles(t *testing.T) {
	for _, c := range []struct{ agent, want string }{
		{"nxy:planner", "planner"},
		{"nxy:reviewer-quick", "reviewer-quick"},
		{"planner", ""},
		{"general-purpose", ""},
		{"other:planner", ""},
		{"", ""},
	} {
		ev, err := Decode(strings.NewReader(`{"hook_event_name":"PreToolUse","tool_name":"Agent","agent_id":"a1","agent_type":"` + c.agent +
			`","tool_input":{"subagent_type":"` + c.agent + `","skill":"` + c.agent + `"}}`))
		if err != nil {
			t.Fatal(err)
		}
		if ev.AgentType != c.agent {
			t.Errorf("%q: AgentType = %q, want it raw", c.agent, ev.AgentType)
		}
		if ev.AgentRole != c.want || ev.Subagent != c.want || ev.Skill != c.want {
			t.Errorf("%q: role %q subagent %q skill %q, want %q", c.agent, ev.AgentRole, ev.Subagent, ev.Skill, c.want)
		}
	}
}
