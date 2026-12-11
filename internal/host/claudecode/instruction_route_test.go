package claudecode

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestRouteInstruction(t *testing.T) {
	choose := domain.Feature{ID: "f1", State: domain.State{Phase: domain.PhaseRouting}, Next: domain.Action{Kind: domain.ChooseRoute}}
	s := InstructionFor(choose, "", "nxy")
	for _, want := range []string{"nxy: feature f1", "feature route small|large", "--why", "completo", "rápido", "Risk", "3"} {
		if !strings.Contains(s, want) {
			t.Errorf("choose route lacks %q:\n%s", want, s)
		}
	}
	edit := domain.Feature{ID: "f1", State: domain.State{Phase: domain.PhaseQuick}, Next: domain.Action{Kind: domain.EditInline}}
	q := InstructionFor(edit, "", "nxy")
	for _, want := range []string{"nxy: feature f1", "feature done", "--risk", "--visual", "feature route large"} {
		if !strings.Contains(q, want) {
			t.Errorf("edit inline lacks %q:\n%s", want, q)
		}
	}
}
