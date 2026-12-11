package views

import (
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/design"
	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestOfferOpensEngineer(t *testing.T) {
	f := baseFeature(domain.PhaseApproval)
	f.Next = domain.Action{Kind: domain.AskApproval}
	d, _ := BuildDecision(f, 0)
	for _, o := range d.Options {
		if o.OpensEngineer {
			t.Errorf("approval option %q opens engineer", o.Label)
		}
	}
	f.Next = domain.Action{Kind: domain.AskQuestions}
	f.Plan.Questions = []domain.Question{{Question: "Which?", Header: "H", Options: []domain.Option{{Label: "A"}}}}
	d, ok := BuildDecision(f, 0)
	if !ok || d.Question != design.OfferQuestion(f.ID) || len(d.Options) != 2 {
		t.Fatalf("offer = %+v, %v", d, ok)
	}
	for _, o := range d.Options {
		if o.OpensEngineer != (o.Label == design.LabelToEngineer) {
			t.Errorf("option %q OpensEngineer = %v", o.Label, o.OpensEngineer)
		}
	}
}

func TestBuildDecision(t *testing.T) {
	// approval, nothing waiting: options carry no argv and are not planned
	f := baseFeature(domain.PhaseApproval)
	f.Next = domain.Action{Kind: domain.AskApproval}
	d, ok := BuildDecision(f, testNow.UnixMilli())
	if !ok || d.Kind != "approval" || d.ID != "F1:approval:2" || d.FeatureID != "F1" || len(d.Options) != 3 || len(d.Rest) != 0 {
		t.Fatalf("approval = %+v, %v", d, ok)
	}
	if d.AskedAt != "2026-11-11T12:00:00Z" || len(d.Body) == 0 || d.Header != "Plan" {
		t.Errorf("approval header = %+v", d)
	}
	for _, o := range d.Options {
		if o.Recommended || o.Action.Planned || o.Action.ID == "" || len(o.Action.Argv) != 0 {
			t.Errorf("option = %+v", o)
		}
	}

	// batch failed: title and the failure as body, Parar asks to confirm
	f = baseFeature(domain.PhaseBatchFailed)
	f.State.Batch = 3
	f.Next = domain.Action{Kind: domain.AskDecision}
	f.SetProof(domain.Proof{Batch: 3, Failure: "boom\nline 2"})
	d, ok = BuildDecision(f, 0)
	if !ok || d.Kind != "batch_failed" || d.Title != "Lote 3 fallido" || len(d.Body) != 2 || d.AskedAt != "" {
		t.Fatalf("batch failed = %+v, %v", d, ok)
	}
	last := d.Options[len(d.Options)-1]
	if last.Action.ID != "parar" || last.Action.Confirm == "" || d.Options[0].Action.Confirm != "" {
		t.Errorf("options = %+v", d.Options)
	}

	// branch with two questions: the second goes to Rest
	f = baseFeature(domain.PhaseBranch)
	f.Next = domain.Action{Kind: domain.AskBranch}
	f.BranchOffer = &domain.BranchOffer{
		Suggest: []string{"feat/x", "main"},
		Branch:  "feat/x",
		Repos: []domain.BranchRepoOffer{
			{Name: "api", Current: "main", Bases: []string{"main", "develop"}},
			{Name: "web", Current: "main", Bases: []string{"main", "develop"}},
		},
	}
	d, ok = BuildDecision(f, 0)
	if !ok || d.Kind != "branch" || len(d.Rest) != 1 || d.Header != "Base" {
		t.Fatalf("branch = %+v, %v", d, ok)
	}
	if !d.Options[0].Recommended {
		t.Errorf("branch options = %+v / %+v", d.Options, d.Rest)
	}

	// a step that is no question
	f = baseFeature(domain.PhaseRunningBatch)
	f.Next = domain.Action{Kind: domain.DispatchImplementer, Batch: 1}
	if _, ok := BuildDecision(f, 0); ok {
		t.Error("a dispatch is not a decision")
	}
}
