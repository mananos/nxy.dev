package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// changeFeature starts a feature and puts it in phase p with two batches done.
func changeFeature(t *testing.T, p domain.Phase) (Hooks, *memStore, string) {
	t.Helper()
	h, st := flowHooks(false)
	r := h.Handle(context.Background(), prompt("/nxy:feature algo"))
	if r.Next == nil {
		t.Fatalf("no feature: %+v", r)
	}
	id := r.Next.Feature.ID
	f := st.feats[id]
	f.State = domain.State{Phase: p, Batches: 2, Steps: []domain.Step{
		{N: 1, Status: domain.StepAccepted}, {N: 2, Status: domain.StepAccepted}}}
	st.feats[id] = f
	return h, st, id
}

func TestChangeCommand(t *testing.T) {
	for _, p := range []domain.Phase{domain.PhaseReviewing, domain.PhaseDocs} {
		h, st, id := changeFeature(t, p)
		r := h.Handle(context.Background(), prompt("/nxy:change  agregá un flag"))
		if r.Deny != "" || r.Next == nil {
			t.Fatalf("%s: response = %+v", p, r)
		}
		f := st.feats[id]
		if f.State.Phase != domain.PhasePlanning || f.Next.Kind != domain.DispatchPlanner {
			t.Errorf("%s: state = %+v next = %+v", p, f.State, f.Next)
		}
		if len(f.ChangeNotes) != 1 || f.ChangeNotes[0] != " agregá un flag" {
			t.Errorf("%s: notes = %q", p, f.ChangeNotes)
		}
	}

	// from an agent: ignored
	h, st, id := changeFeature(t, domain.PhaseReviewing)
	ev := prompt("/nxy:change algo")
	ev.PromptFromAgent = true
	h.Handle(context.Background(), ev)
	if f := st.feats[id]; f.State.Phase != domain.PhaseReviewing || len(f.ChangeNotes) != 0 {
		t.Errorf("agent prompt changed the feature: %+v", f)
	}

	// other phases: denied saying when
	for _, p := range []domain.Phase{domain.PhaseRunningBatch, domain.PhaseApproval} {
		h, st, id := changeFeature(t, p)
		r := h.Handle(context.Background(), prompt("/nxy:change algo"))
		if !strings.Contains(r.Deny, "lotes") || !strings.Contains(r.Deny, "Cambiar") {
			t.Errorf("%s: deny = %q", p, r.Deny)
		}
		if f := st.feats[id]; f.State.Phase != p || len(f.ChangeNotes) != 0 {
			t.Errorf("%s: feature changed: %+v", p, f)
		}
	}

	// empty text and no feature
	h, _, _ = changeFeature(t, domain.PhaseReviewing)
	if r := h.Handle(context.Background(), prompt("/nxy:change  ")); !strings.Contains(r.Deny, "uso: /nxy:change") {
		t.Errorf("empty: deny = %q", r.Deny)
	}
	h2, _ := flowHooks(false)
	if r := h2.Handle(context.Background(), prompt("/nxy:change algo")); r.Deny == "" {
		t.Errorf("no feature: %+v", r)
	}

	// as a Skill: denied
	sk := HookEvent{Name: "PreToolUse", Tool: "Skill", Skill: "nxy:change"}
	if r := h.Handle(context.Background(), sk); !strings.Contains(r.Deny, "/nxy:change <qué cambiar>") {
		t.Errorf("skill: deny = %q", r.Deny)
	}
	sk.AgentID = "a1"
	if r := h.Handle(context.Background(), sk); !strings.Contains(r.Deny, "/nxy:change <qué cambiar>") {
		t.Errorf("skill from subagent: deny = %q", r.Deny)
	}
}
