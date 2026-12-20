package claudecode

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestReviewEngineInstruction(t *testing.T) {
	mk := func(engine string, quick bool, lenses ...domain.LensRun) domain.Feature {
		return domain.Feature{
			ID:     "f1",
			Next:   domain.Action{Kind: domain.DispatchReviewer},
			State:  domain.State{Phase: domain.PhaseReviewing},
			Review: &domain.Review{Engine: engine, Quick: quick, Lenses: lenses},
		}
	}
	cmd := `"/bin/nxy" review lenses --feature f1`

	// agent (and unset): today's text, no command
	for _, eng := range []string{"", domain.EngineAgent} {
		s := InstructionFor(mk(eng, false, domain.LensRun{Name: "api"}, domain.LensRun{Name: "base"}), "", "/bin/nxy")
		if strings.Contains(s, "review lenses") || !strings.Contains(s, "2 Agent tool calls in ONE single response") {
			t.Errorf("engine %q: %s", eng, s)
		}
	}
	// claude-p, full: one command, timeout, not in background
	s := InstructionFor(mk(domain.EngineClaudeP, false, domain.LensRun{Name: "api"}, domain.LensRun{Name: "base"}), "", "/bin/nxy")
	if !strings.Contains(s, cmd) || !strings.Contains(s, "timeout 600000") || !strings.Contains(s, "not in the background") || strings.Contains(s, "Agent tool") {
		t.Errorf("claude-p full: %s", s)
	}
	// claude-p, quick: same command
	s = InstructionFor(mk(domain.EngineClaudeP, true, domain.LensRun{Name: "base"}), "", "/bin/nxy")
	if !strings.Contains(s, cmd) || strings.Contains(s, "Agent tool") {
		t.Errorf("claude-p quick: %s", s)
	}
	// claude-p, only fallback lenses left: agent with the notice
	s = InstructionFor(mk(domain.EngineClaudeP, false,
		domain.LensRun{Name: "api", Fallback: "timeout"},
		domain.LensRun{Name: "base", Saved: true}), "", "/bin/nxy")
	if strings.Contains(s, "review lenses") || !strings.Contains(s, "`nxy:reviewer`") || !strings.Contains(s, "feature f1 review api") ||
		!strings.Contains(s, "api") || !strings.Contains(s, "timeout") {
		t.Errorf("fallback: %s", s)
	}
	s = InstructionFor(mk(domain.EngineClaudeP, true, domain.LensRun{Name: "base", Fallback: "claude sin login"}), "", "/bin/nxy")
	if !strings.Contains(s, "`nxy:reviewer-quick`") || !strings.Contains(s, "claude sin login") {
		t.Errorf("fallback quick: %s", s)
	}
	// a pending lens without fallback beats the fallback ones: run the command first
	s = InstructionFor(mk(domain.EngineClaudeP, false,
		domain.LensRun{Name: "api", Fallback: "timeout"}, domain.LensRun{Name: "base"}), "", "/bin/nxy")
	if !strings.Contains(s, cmd) {
		t.Errorf("mixed: %s", s)
	}
	// engine changed half way to agent: the lens with fallback goes as an agent like the rest
	s = InstructionFor(mk(domain.EngineAgent, false,
		domain.LensRun{Name: "api", Fallback: "timeout"}, domain.LensRun{Name: "base"}), "", "/bin/nxy")
	if strings.Contains(s, "review lenses") || !strings.Contains(s, "feature f1 review base") {
		t.Errorf("changed to agent: %s", s)
	}
}
