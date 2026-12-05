package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

// extensionFeature is a feature whose batch 1 is done and that is reviewing, with the proofs of
// the first round stored.
func extensionFeature(t *testing.T) (Hooks, *memStore, domain.Feature) {
	t.Helper()
	h, st := flowHooks(false)
	f := approvalFeature(t, h, validPlan())
	h.Handle(context.Background(), askPost(f, plan.ApprovalQuestion(f.ID, 1), plan.Approve))
	g := st.feats[f.ID]
	g.Base = "abc123"
	g.State.Phase = domain.PhaseReviewing
	g.State.Steps = []domain.Step{{N: 1, Status: domain.StepAccepted}}
	g.Affected = &domain.AffectedRun{Source: "suite"}
	g.Review = &domain.Review{Risk: domain.RiskLow}
	g.Docs = &domain.Docs{Terms: []string{"x"}}
	st.feats[f.ID] = g
	return h, st, g
}

func TestExtensionPlanKeepsDoneBatches(t *testing.T) {
	ctx := context.Background()
	h, st, f := extensionFeature(t)
	if r := h.Handle(ctx, prompt("/nxy:change agregá un segundo flag")); r.Deny != "" || r.Next == nil {
		t.Fatalf("change: %+v", r)
	}

	// the planner is told which batches are done and what the note asks
	r := h.Handle(ctx, agentEv("PreToolUse", "nxy:planner"))
	if !strings.Contains(r.Prompt, "already done") || !strings.Contains(r.Prompt, "agregá un segundo flag") {
		t.Errorf("planner prompt lacks the done batches or the note: %q", r.Prompt)
	}

	// a plan with no batch after the done ones is refused
	same := validPlan()
	same.Batches[0].Title = "rewritten"
	res, err := h.SavePlan(ctx, f.ID, planReader(t, same))
	if err != nil || len(res.Problems) == 0 {
		t.Fatalf("plan without a new batch: res = %+v err = %v", res, err)
	}

	// a plan that rewrites batch 1 keeps it as it was, and adds batch 2
	ext := validPlan()
	ext.Batches[0].Title = "rewritten"
	ext.Batches = append(ext.Batches, domain.Batch{
		N: 2, Title: "second", Covers: []string{"R1"},
		Change: []domain.Change{{At: "cmd/main.go:20", What: "second flag"}},
		Test:   domain.BatchTest{Kind: domain.BatchTestNew, Name: "TestSecond", Accept: "go test ./cmd/"},
		Risk:   domain.RiskLow,
	})
	res, err = h.SavePlan(ctx, f.ID, planReader(t, ext))
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("extension: res = %+v err = %v", res, err)
	}
	g := st.feats[f.ID]
	if len(g.Plan.Batches) != 2 || g.Plan.Batches[0].Title != "flag" || g.Plan.Batches[1].Title != "second" {
		t.Errorf("batches = %+v", g.Plan.Batches)
	}
	if g.State.Phase != domain.PhaseApproval || g.State.Steps[0].Status != domain.StepAccepted {
		t.Errorf("state = %+v", g.State)
	}

	// approving runs only the new batch, with no branch question and the same base
	r = h.Handle(ctx, askPost(g, plan.ApprovalQuestion(f.ID, g.PlanRev), plan.Approve))
	if r.Next == nil {
		t.Fatalf("approve: %+v", r)
	}
	g = st.feats[f.ID]
	if g.State.Phase != domain.PhaseRunningBatch || g.Next.Kind != domain.DispatchImplementer || g.Next.Batch != 2 {
		t.Errorf("after approve: state = %+v next = %+v", g.State, g.Next)
	}
	if g.BranchOffer != nil || g.Base != "abc123" {
		t.Errorf("branch offer = %+v base = %q", g.BranchOffer, g.Base)
	}
	if g.Affected != nil || g.Review != nil || g.Docs != nil {
		t.Errorf("the first round's proofs stayed: %+v %+v %+v", g.Affected, g.Review, g.Docs)
	}
}
