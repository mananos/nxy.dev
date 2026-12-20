package review

import "testing"

func TestAgentDefaults(t *testing.T) {
	m, e := AgentDefaults("---\nname: reviewer\nmodel: sonnet\neffort: high\ntools: Read\n---\n\nbody\nmodel: nope\n")
	if m != "sonnet" || e != "high" {
		t.Errorf("got %q %q", m, e)
	}
	if m, e := AgentDefaults("---\nname: x\n---\nbody"); m != "" || e != "" {
		t.Errorf("missing keys: %q %q", m, e)
	}
	if m, e := AgentDefaults("no frontmatter"); m != "" || e != "" {
		t.Errorf("no frontmatter: %q %q", m, e)
	}
}
