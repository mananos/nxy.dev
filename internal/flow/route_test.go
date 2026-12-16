package flow

import (
	"errors"
	"reflect"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestAdoptedGoesToTheAffectedTests(t *testing.T) {
	a, as := feed(t, st{}, Event{Kind: Adopted})
	if a.Phase != domain.PhaseAffected || !a.Quick || !reflect.DeepEqual(as, acs(domain.RunAffected)) {
		t.Fatalf("adopted: %+v %+v", a, as)
	}
	// a feature that already started does not adopt anything
	if _, _, err := Next(st{Phase: domain.PhaseQuick, Quick: true}, Event{Kind: Adopted}); !errors.Is(err, ErrOutOfOrder) {
		t.Errorf("adopted in the quick phase: %v", err)
	}
}

func TestRouteFlow(t *testing.T) {
	// a request picks the road first; /nxy:engineer never does
	s, as := feed(t, st{}, Event{Kind: Requested})
	if s.Phase != domain.PhaseRouting || !reflect.DeepEqual(as, acs(domain.ChooseRoute)) {
		t.Fatalf("requested: %+v %+v", s, as)
	}
	if s.Phase.Public() != domain.Working || s.Phase.Label() != "Eligiendo camino" {
		t.Errorf("routing public/label: %v %q", s.Phase.Public(), s.Phase.Label())
	}
	if domain.PhaseQuick.Public() != domain.Working || domain.PhaseQuick.Label() != "Cambio rápido" {
		t.Errorf("quick public/label")
	}
	for _, k := range []domain.ActionKind{domain.ChooseRoute, domain.EditInline} {
		if !(domain.Action{Kind: k}).MainThread() {
			t.Errorf("%s is not a main thread action", k)
		}
	}
	e, as := feed(t, st{}, Event{Kind: Requested, Engineer: true})
	if e.Phase != domain.PhaseDesigning || e.Quick || !reflect.DeepEqual(as, acs(domain.DesignDebate)) {
		t.Fatalf("engineer: %+v %+v", e, as)
	}

	// large: the current flow
	l, as := feed(t, s, Event{Kind: RouteChosen})
	if l.Phase != domain.PhasePlanning || l.Quick || !reflect.DeepEqual(as, acs(domain.DispatchPlanner)) {
		t.Fatalf("large: %+v %+v", l, as)
	}

	// small: edit inline, then the affected tests once
	q, as := feed(t, s, Event{Kind: RouteChosen, Small: true})
	if q.Phase != domain.PhaseQuick || !q.Quick || !reflect.DeepEqual(as, acs(domain.EditInline)) {
		t.Fatalf("small: %+v %+v", q, as)
	}
	a, as := feed(t, q, Event{Kind: QuickDone})
	if a.Phase != domain.PhaseAffected || !a.Quick || !reflect.DeepEqual(as, acs(domain.RunAffected)) {
		t.Fatalf("quick done: %+v %+v", a, as)
	}

	// without risk it closes after the affected tests: no review, no docs search
	c, as := feed(t, a, Event{Kind: Green, NoReview: true})
	if c.Phase != domain.PhaseDone || c.Outcome != domain.OutcomeSuccess || !reflect.DeepEqual(as, acs(domain.Close)) {
		t.Fatalf("close: %+v %+v", c, as)
	}
	// with rule candidates it asks first
	c, as = feed(t, a, Event{Kind: Green, NoReview: true, Candidates: true})
	if c.Phase != domain.PhaseRules || !reflect.DeepEqual(as, acs(domain.AskRules, domain.Notify)) {
		t.Fatalf("candidates: %+v %+v", c, as)
	}
	// with risk the review runs, and then it closes without the docs search
	r, as := feed(t, a, Event{Kind: Green})
	if r.Phase != domain.PhaseReviewing || !reflect.DeepEqual(as, acs(domain.DispatchReviewer)) {
		t.Fatalf("review: %+v %+v", r, as)
	}
	c, as = feed(t, r, Event{Kind: ReviewDone})
	if c.Phase != domain.PhaseDone || !reflect.DeepEqual(as, acs(domain.Close)) {
		t.Fatalf("review clean: %+v %+v", c, as)
	}
	// NoReview does nothing in the large flow
	g, _ := feed(t, st{Phase: domain.PhaseAffected, Batches: 2}, Event{Kind: Green, NoReview: true})
	if g.Phase != domain.PhaseReviewing {
		t.Errorf("large affected green: %+v", g)
	}
	// red affected tests keep the road: one fix, then the user decides
	f, as := feed(t, a, Event{Kind: Red})
	if f.Phase != domain.PhaseAffectedFix || !f.Quick || !reflect.DeepEqual(as, one(domain.Action{Kind: domain.DispatchAffectedFix, Retry: true})) {
		t.Fatalf("red: %+v %+v", f, as)
	}

	// a small change that grows goes to the planner
	g, as = feed(t, q, Event{Kind: RouteChosen})
	if g.Phase != domain.PhasePlanning || g.Quick || !reflect.DeepEqual(as, acs(domain.DispatchPlanner)) {
		t.Fatalf("grows: %+v %+v", g, as)
	}

	// the user says "rapido" before approving the plan
	for _, p := range []domain.Phase{domain.PhasePlanning, domain.PhaseQuestions, domain.PhaseApproval, domain.PhaseChangeNote} {
		got, as, err := Next(st{Phase: p, Batches: 2}, Event{Kind: RouteChosen, Small: true})
		if err != nil || got.Phase != domain.PhaseQuick || !got.Quick || !reflect.DeepEqual(as, acs(domain.EditInline)) {
			t.Errorf("%s: %+v %+v %v", p, got, as, err)
		}
		if _, _, err := Next(st{Phase: p}, Event{Kind: RouteChosen}); !errors.Is(err, ErrOutOfOrder) {
			t.Errorf("%s large: %v", p, err)
		}
	}
	// small again from quick is out of order, not a trip to the planner
	if _, _, err := Next(st{Phase: domain.PhaseQuick}, Event{Kind: RouteChosen, Small: true}); !errors.Is(err, ErrOutOfOrder) {
		t.Errorf("quick small: %v", err)
	}

	// but not once the batches run
	if _, _, err := Next(st{Phase: domain.PhaseBranch, Batches: 2}, Event{Kind: RouteChosen, Small: true}); !errors.Is(err, ErrOutOfOrder) {
		t.Errorf("branch: %v", err)
	}

	// stop works in both new phases
	for _, p := range []domain.Phase{domain.PhaseRouting, domain.PhaseQuick} {
		got, _, err := Next(st{Phase: p}, Event{Kind: Stop})
		if err != nil || got.Phase != domain.PhaseDone {
			t.Errorf("stop %s: %+v %v", p, got, err)
		}
	}
}
