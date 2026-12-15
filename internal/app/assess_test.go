package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/review"
)

func TestAssessReview(t *testing.T) {
	ctx := context.Background()
	mk := func(phase domain.Phase, quick bool, risk domain.RiskDecl) (Hooks, string, domain.Feature) {
		h, st := flowHooks(false)
		h.Changes = fakeChanges{head: "abc", changed: []string{"cmd/main.go"}}
		h.RiskPaths = fakeRiskPaths{"go.mod": 5}
		f := domain.Feature{
			Repo: "repo:/p", ProjectDir: "/p", Base: "abc", Risk: risk,
			Plan:  &domain.Plan{Batches: []domain.Batch{{Risk: domain.RiskLow}}},
			State: domain.State{Phase: phase, Quick: quick},
		}
		id, err := st.CreateFeature(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		f.ID = id
		return h, id, f
	}

	t.Run("same tier as prepareReview", func(t *testing.T) {
		for _, risk := range []domain.RiskDecl{
			{Declared: true},
			{Declared: true, Items: []domain.RiskItem{{N: 3, Why: "contrato"}}},
			{},
		} {
			h, id, f := mk(domain.PhaseReviewing, false, risk)
			a, err := h.AssessReview(ctx, "", id)
			if err != nil {
				t.Fatal(err)
			}
			rv := h.prepareReview(ctx, f)
			if (a.Tier == review.TierQuick) != rv.Quick || a.Risk != rv.Risk {
				t.Errorf("assess = %+v, review = %+v", a, rv)
			}
			if a.Version != 1 || a.Feature != id || !a.ReviewDue {
				t.Errorf("assess = %+v", a)
			}
		}
	})

	t.Run("small road with risk none needs no review", func(t *testing.T) {
		h, id, _ := mk(domain.PhaseAffected, true, domain.RiskDecl{Declared: true})
		a, err := h.AssessReview(ctx, "", id)
		if err != nil {
			t.Fatal(err)
		}
		if a.ReviewDue {
			t.Errorf("review due on small road with risk none: %+v", a)
		}
		h, id, _ = mk(domain.PhaseAffected, true, domain.RiskDecl{Declared: true, Items: []domain.RiskItem{{N: 4, Why: "carrera"}}})
		if a, err = h.AssessReview(ctx, "", id); err != nil || !a.ReviewDue || a.Tier != review.TierFull {
			t.Errorf("assess = %+v err = %v", a, err)
		}
	})

	t.Run("small road affected run: undeclared risk is reviewed, risk none closes", func(t *testing.T) {
		for _, c := range []struct {
			name     string
			risk     domain.RiskDecl
			reviewed bool
		}{
			{"undeclared", domain.RiskDecl{}, true},
			{"risk none", domain.RiskDecl{Declared: true}, false},
		} {
			h, st, _, id := affectedHooks(t, "", GraphResult{Status: GraphOK, Tests: []string{"pkg/a_test.go"}})
			h.Trees = fakeTrees{markerTree{"go.mod": true, "pkg/a.go": true}}
			f := st.feats[id]
			f.State.Quick, f.Risk = true, c.risk
			st.feats[id] = f
			r, err := h.RunAffected(ctx, id)
			if err != nil || r.Verdict != AffectedGreen {
				t.Fatalf("%s: r = %+v err = %v", c.name, r, err)
			}
			if got := st.feats[id].State.Phase == domain.PhaseReviewing; got != c.reviewed {
				t.Errorf("%s: phase = %s, want reviewed = %v", c.name, st.feats[id].State.Phase, c.reviewed)
			}
		}
	})

	t.Run("no active feature", func(t *testing.T) {
		h, _ := flowHooks(false)
		if _, err := h.AssessReview(ctx, "/p", ""); !errors.Is(err, ErrNoActiveFeature) {
			t.Errorf("err = %v", err)
		}
	})
}
