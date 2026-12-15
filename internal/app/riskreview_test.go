package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/affected"
	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestReviewDepthFromRisk(t *testing.T) {
	ctx := context.Background()
	mk := func(changed []string, r domain.RiskDecl) domain.Review {
		h, _ := flowHooks(false)
		h.Changes = fakeChanges{changed: changed}
		h.RiskPaths = fakeRiskPaths{"go.mod": 5}
		f := domain.Feature{ProjectDir: "/p", Risk: r, Plan: &domain.Plan{Batches: []domain.Batch{{Risk: domain.RiskLow}}}}
		return h.prepareReview(ctx, f)
	}
	decl := func(n int, visual bool) domain.RiskDecl {
		return domain.RiskDecl{Declared: true, Visual: visual, Items: []domain.RiskItem{{N: n, Why: "motivo"}}}
	}

	if rv := mk([]string{"cmd/main.go"}, domain.RiskDecl{Declared: true}); !rv.Quick || rv.Risk != domain.RiskLow {
		t.Errorf("none = %+v", rv)
	}
	if rv := mk([]string{"cmd/main.go"}, decl(3, false)); rv.Quick || rv.Risk != domain.RiskMedium || rv.RiskWhy == "" {
		t.Errorf("item 3 = %+v", rv)
	}
	if rv := mk([]string{"cmd/main.go"}, decl(2, false)); rv.Quick || rv.Risk != domain.RiskHigh {
		t.Errorf("item 2 = %+v", rv)
	}
	if rv := mk([]string{"cmd/main.go"}, decl(1, false)); rv.Risk != domain.RiskHigh {
		t.Errorf("item 1 = %+v", rv)
	}
	if rv := mk([]string{"web/style.css"}, decl(6, true)); !rv.Quick || rv.Risk != domain.RiskLow {
		t.Errorf("visual = %+v", rv)
	}
	if rv := mk([]string{"cmd/main.go", "go.mod"}, domain.RiskDecl{Declared: true}); rv.Quick || rv.Risk != domain.RiskMedium {
		t.Errorf("path = %+v", rv)
	}
	if rv := mk([]string{"cmd/main.go"}, domain.RiskDecl{}); rv.Quick || rv.Risk == domain.RiskLow {
		t.Errorf("undeclared = %+v", rv)
	}
	if rv := mk([]string{"agents/planner.md"}, domain.RiskDecl{Declared: true}); rv.Quick {
		t.Errorf("agents md = %+v", rv)
	}

	// empty and unread files go full
	full := func(tree FileTrees) domain.Review {
		h, _ := flowHooks(false)
		h.Trees = tree
		h.Changes = fakeChanges{changed: []string{"cmd/main.go"}}
		f := domain.Feature{ProjectDir: "/p", Risk: domain.RiskDecl{Declared: true}, Plan: &domain.Plan{Batches: []domain.Batch{{Risk: domain.RiskLow}}}}
		return h.prepareReview(ctx, f)
	}
	if rv := full(riskEmptyTrees{}); rv.Quick {
		t.Errorf("empty = %+v", rv)
	}
	{
		h, _ := flowHooks(false)
		h.Changes = fakeChanges{err: errors.New("git")}
		f := domain.Feature{ProjectDir: "/p", Base: "abc", Risk: domain.RiskDecl{Declared: true}, Plan: &domain.Plan{Batches: []domain.Batch{{Risk: domain.RiskLow}}}}
		if rv := h.prepareReview(ctx, f); rv.Quick {
			t.Errorf("no diff = %+v", rv)
		}
	}
	h, _ := flowHooks(false)
	h.Trees = nil
	h.Changes = fakeChanges{changed: []string{"cmd/main.go"}}
	f := domain.Feature{ProjectDir: "/p", Risk: domain.RiskDecl{Declared: true}, Plan: &domain.Plan{Batches: []domain.Batch{{Risk: domain.RiskLow}}}}
	if rv := h.prepareReview(ctx, f); rv.Quick {
		t.Errorf("unread = %+v", rv)
	}
}

type riskEmptyTrees struct{}

type riskEmptyTree struct{}

func (riskEmptyTree) Read(string) ([]byte, bool) { return nil, true }

func (riskEmptyTrees) Tree(string) affected.Tree { return riskEmptyTree{} }

func TestImplementerRiskLine(t *testing.T) {
	stop := func(result string) domain.RiskDecl {
		h, st := flowHooks(false)
		id := runningFeature(t, h, 1)
		ev := implStop()
		ev.AgentResult = result
		h.Handle(context.Background(), ev)
		return st.feats[id].Risk
	}
	if r := stop("listo\nrisk: item 4 (carrera en el cache)"); !r.Has(4) || !r.Fires() {
		t.Errorf("risk = %+v", r)
	}
	if r := stop("listo\nrisk: none"); r.Fires() {
		t.Errorf("none = %+v", r)
	}
	if r := stop("listo\nrisk: item 9 (nada)"); len(r.Items) != 0 {
		t.Errorf("invalid = %+v", r)
	}

	// it never lowers: an earlier item stays
	h, st := flowHooks(false)
	id := runningFeature(t, h, 1)
	f := st.feats[id]
	f.Risk = domain.RiskDecl{Declared: true, Items: []domain.RiskItem{{N: 2, Why: "auth"}}}
	st.feats[id] = f
	ev := implStop()
	ev.AgentResult = "listo\nrisk: item 5 (CI)\nrisk: none"
	h.Handle(context.Background(), ev)
	if r := st.feats[id].Risk; !r.Has(2) || !r.Has(5) {
		t.Errorf("union = %+v", r)
	}
}
