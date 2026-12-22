package claudecode

import (
	"strings"
	"testing"
)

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
