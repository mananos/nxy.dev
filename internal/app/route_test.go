package app

import (
	"context"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

type fakeRiskPaths map[string]int

func (r fakeRiskPaths) Paths(string) map[string]int { return r }

func routeHooks(t *testing.T, phase domain.Phase, changed ...string) (Hooks, *memStore, string) {
	t.Helper()
	h, st := flowHooks(false)
	h.Shell = &cmdShell{exit: map[string]int{}}
	h.Graph = fakeGraph{GraphResult{Status: GraphOK, Tests: []string{"pkg/a_test.go"}}}
	h.Trees = fakeTrees{markerTree{"go.mod": true}}
	h.Changes = fakeChanges{head: "abc", changed: changed, files: []string{"pkg/a.go", "pkg/a_test.go"}}
	h.RiskPaths = fakeRiskPaths{".github/**": 5, "go.mod": 5}
	id, err := st.CreateFeature(context.Background(), domain.Feature{
		Repo: "repo:/p", ProjectDir: "/p", Request: "cambiá el color del botón\notra línea",
		State: domain.State{Phase: phase},
	})
	if err != nil {
		t.Fatal(err)
	}
	return h, st, id
}

func TestFeatureRoute(t *testing.T) {
	ctx := context.Background()

	t.Run("small", func(t *testing.T) {
		h, st, id := routeHooks(t, domain.PhaseRouting)
		f, err := h.ChooseRoute(ctx, "", id, true, "un color")
		if err != nil {
			t.Fatal(err)
		}
		if f.State.Phase != domain.PhaseQuick || !f.State.Quick || f.Next.Kind != domain.EditInline {
			t.Errorf("state = %+v next = %+v", f.State, f.Next)
		}
		got := st.feats[id]
		if got.Route != domain.RouteSmall || got.RouteWhy != "un color" || got.Base != "abc" {
			t.Errorf("feature = %+v", got)
		}
		if got.Plan == nil || len(got.Plan.Batches) != 0 || len(got.Plan.Criteria) != 1 ||
			got.Plan.Criteria[0].ID != "R1" || got.Plan.Criteria[0].Test != domain.TestExisting ||
			got.Plan.Criteria[0].Text != "cambiá el color del botón" {
			t.Errorf("plan = %+v", got.Plan)
		}
	})

	t.Run("small from the active feature of the dir", func(t *testing.T) {
		h, _, _ := routeHooks(t, domain.PhaseRouting)
		f, err := h.ChooseRoute(ctx, "/p", "", true, "x")
		if err != nil || f.State.Phase != domain.PhaseQuick {
			t.Fatalf("f = %+v err = %v", f.State, err)
		}
	})

	t.Run("small is refused after the plan is approved", func(t *testing.T) {
		h, st, id := routeHooks(t, domain.PhaseReviewing)
		if _, err := h.ChooseRoute(ctx, "", id, true, "x"); err == nil {
			t.Fatal("want an error")
		}
		if st.feats[id].Route != "" || st.feats[id].Plan != nil {
			t.Errorf("stored %+v", st.feats[id])
		}
	})

	t.Run("large from routing", func(t *testing.T) {
		h, st, id := routeHooks(t, domain.PhaseRouting)
		f, err := h.ChooseRoute(ctx, "", id, false, "toca varias capas")
		if err != nil {
			t.Fatal(err)
		}
		if f.State.Phase != domain.PhasePlanning || f.Next.Kind != domain.DispatchPlanner || f.State.Quick {
			t.Errorf("state = %+v next = %+v", f.State, f.Next)
		}
		if got := st.feats[id]; got.Route != domain.RouteLarge || got.RouteWhy != "toca varias capas" || len(got.Started) != 0 {
			t.Errorf("feature = %+v", got)
		}
	})

	t.Run("large from quick starts from what was done", func(t *testing.T) {
		h, st, id := routeHooks(t, domain.PhaseRouting, "pkg/a.go", "pkg/b.go")
		if _, err := h.ChooseRoute(ctx, "", id, true, "chico"); err != nil {
			t.Fatal(err)
		}
		f, err := h.ChooseRoute(ctx, "", id, false, "creció")
		if err != nil {
			t.Fatal(err)
		}
		if f.State.Phase != domain.PhasePlanning || f.Next.Kind != domain.DispatchPlanner || f.State.Quick {
			t.Errorf("state = %+v next = %+v", f.State, f.Next)
		}
		got := st.feats[id]
		if got.Plan != nil || got.Route != domain.RouteLarge || len(got.Started) != 2 || got.Started[0] != "pkg/a.go" {
			t.Errorf("feature = %+v", got)
		}
	})
}

func TestQuickDone(t *testing.T) {
	ctx := context.Background()
	toQuick := func(t *testing.T, changed ...string) (Hooks, *memStore, string) {
		t.Helper()
		h, st, id := routeHooks(t, domain.PhaseRouting, changed...)
		if _, err := h.ChooseRoute(ctx, "", id, true, "chico"); err != nil {
			t.Fatal(err)
		}
		return h, st, id
	}
	finish := func(t *testing.T, h Hooks, id string) domain.Feature {
		t.Helper()
		r, err := h.RunAffected(ctx, id)
		if err != nil || r.Verdict != AffectedGreen || !r.Recorded {
			t.Fatalf("r = %+v err = %v", r, err)
		}
		return r.Feature
	}

	t.Run("only in the quick path", func(t *testing.T) {
		h, _, id := routeHooks(t, domain.PhaseRouting)
		if _, err := h.QuickDone(ctx, "", id, "Risk: none", false); err == nil {
			t.Fatal("want an error")
		}
	})

	t.Run("a bad declaration is refused", func(t *testing.T) {
		h, st, id := toQuick(t, "pkg/a.go")
		if _, err := h.QuickDone(ctx, "", id, "sin riesgo", false); err == nil {
			t.Fatal("want an error")
		}
		if st.feats[id].State.Phase != domain.PhaseQuick {
			t.Errorf("phase = %s", st.feats[id].State.Phase)
		}
	})

	t.Run("no risk closes after the affected tests, no review", func(t *testing.T) {
		h, st, id := toQuick(t, "pkg/a.go")
		f, err := h.QuickDone(ctx, "", id, "Risk: none", false)
		if err != nil {
			t.Fatal(err)
		}
		if f.State.Phase != domain.PhaseAffected || f.Next.Kind != domain.RunAffected {
			t.Fatalf("state = %+v next = %+v", f.State, f.Next)
		}
		if got := st.feats[id]; !got.Risk.Declared || got.Risk.Fires() {
			t.Errorf("risk = %+v", got.Risk)
		}
		end := finish(t, h, id)
		if end.State.Phase == domain.PhaseReviewing || end.State.Phase == domain.PhaseDocsCheck {
			t.Errorf("phase = %s", end.State.Phase)
		}
	})

	t.Run("a declared risk goes to review", func(t *testing.T) {
		h, st, id := toQuick(t, "pkg/a.go")
		if _, err := h.QuickDone(ctx, "", id, "Risk: item 3 (cambia un contrato)", false); err != nil {
			t.Fatal(err)
		}
		if end := finish(t, h, id); end.State.Phase != domain.PhaseReviewing {
			t.Errorf("phase = %s", end.State.Phase)
		}
		if !st.feats[id].Risk.Has(3) {
			t.Errorf("risk = %+v", st.feats[id].Risk)
		}
	})

	t.Run("the paths raise the risk and say so", func(t *testing.T) {
		h, st, id := toQuick(t, "pkg/a.go", ".github/workflows/ci.yml")
		if _, err := h.QuickDone(ctx, "", id, "Risk: none", false); err != nil {
			t.Fatal(err)
		}
		r := st.feats[id].Risk
		if len(r.Items) != 1 || r.Items[0].N != 5 || !r.Items[0].Raised || r.Items[0].Why != ".github/workflows/ci.yml" {
			t.Fatalf("risk = %+v", r)
		}
		if end := finish(t, h, id); end.State.Phase != domain.PhaseReviewing {
			t.Errorf("phase = %s", end.State.Phase)
		}
	})

	t.Run("visual does not escalate, unless a path raises something", func(t *testing.T) {
		h, st, id := toQuick(t, "web/style.css")
		if _, err := h.QuickDone(ctx, "", id, "Risk: item 6 (solo estilos)", true); err != nil {
			t.Fatal(err)
		}
		if r := st.feats[id].Risk; !r.Visual || r.Fires() {
			t.Fatalf("risk = %+v", r)
		}
		if end := finish(t, h, id); end.State.Phase == domain.PhaseReviewing {
			t.Errorf("phase = %s", end.State.Phase)
		}

		h2, st2, id2 := toQuick(t, "web/style.css", "go.mod")
		if _, err := h2.QuickDone(ctx, "", id2, "Risk: item 6 (solo estilos)", true); err != nil {
			t.Fatal(err)
		}
		if r := st2.feats[id2].Risk; r.Visual || !r.Fires() {
			t.Fatalf("risk = %+v", r)
		}
	})

	t.Run("item 6 without the visual flag fires", func(t *testing.T) {
		h, st, id := toQuick(t, "pkg/a.go")
		if _, err := h.QuickDone(ctx, "", id, "Risk: item 6 (nada lo cubre)", false); err != nil {
			t.Fatal(err)
		}
		if r := st.feats[id].Risk; r.Visual || !r.Fires() {
			t.Errorf("risk = %+v", r)
		}
	})

	t.Run("it never lowers the risk", func(t *testing.T) {
		h, st, id := toQuick(t, "pkg/a.go")
		if _, err := st.mutateRisk(id, domain.RiskDecl{Declared: true, Items: []domain.RiskItem{{N: 2, Why: "auth"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.QuickDone(ctx, "", id, "Risk: none", false); err != nil {
			t.Fatal(err)
		}
		if r := st.feats[id].Risk; !r.Has(2) || !r.Fires() {
			t.Errorf("risk = %+v", r)
		}
	})
}

// mutateRisk sets the risk of a stored feature, as an earlier step would have.
func (m *memStore) mutateRisk(id string, r domain.RiskDecl) (domain.Feature, error) {
	f := m.feats[id]
	f.Risk = r
	m.feats[id] = f
	return f, nil
}
