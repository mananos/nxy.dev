package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
	"github.com/mananos/nxy.dev/v2/internal/route"
)

// routeTarget is the feature to act on: the one with that id, or the active one of the repo dir belongs to.
func (h Hooks) routeTarget(ctx context.Context, dir, id string) (domain.Feature, error) {
	if h.Store == nil {
		return domain.Feature{}, ErrNoActiveFeature
	}
	if id != "" {
		f, err := h.Store.Feature(ctx, id)
		if err != nil {
			return domain.Feature{}, fmt.Errorf("feature %s: %w", id, err)
		}
		return f, nil
	}
	f, ok, err := h.activeIn(ctx, dir)
	if err != nil {
		return domain.Feature{}, err
	}
	if !ok {
		return domain.Feature{}, ErrNoActiveFeature
	}
	return f, nil
}

// minimalPlan is the plan of a small change: R1 is the request, proved by the tests that exist, no batches.
func minimalPlan(request string) *domain.Plan {
	first, _, _ := strings.Cut(strings.TrimSpace(request), "\n")
	first = strings.TrimSpace(first)
	return &domain.Plan{
		Title:    first,
		Criteria: []domain.Criterion{{ID: "R1", Text: first, Test: domain.TestExisting}},
	}
}

// ChooseRoute records the path the main thread picked (small or large) with its reason. Small is
// valid until the plan is approved and fixes the base and a minimal plan; large is valid from the
// routing or the quick path and, from the quick path, keeps the files already changed as the
// planner's starting point. The feature is found by id, or as the active one of dir.
func (h Hooks) ChooseRoute(ctx context.Context, dir, id string, small bool, why string) (domain.Feature, error) {
	f, err := h.routeTarget(ctx, dir, id)
	if err != nil {
		return domain.Feature{}, err
	}
	nf, _, err := h.advanceWith(ctx, f.ID, flow.Event{Kind: flow.RouteChosen, Small: small}, func(x *domain.Feature) error {
		x.RouteWhy = strings.TrimSpace(why)
		if small {
			x.Route = domain.RouteSmall
			x.Plan = minimalPlan(x.Request)
			x.Started = nil
			if x.Base == "" && h.Changes != nil {
				x.Base = h.Changes.Head(x.ProjectDir)
			}
			return nil
		}
		x.Route = domain.RouteLarge
		if x.State.Phase == domain.PhaseQuick {
			x.Plan = nil
			x.PlanRev = 0
			x.Started = nil
			if h.Changes != nil {
				files, cerr := h.Changes.Changed(ctx, x.ProjectDir, x.Base)
				if cerr != nil {
					return fmt.Errorf("no pude ver lo ya cambiado: %w", cerr)
				}
				x.Started = files
			}
		}
		return nil
	})
	if err != nil {
		return domain.Feature{}, err
	}
	return nf, nil
}

// QuickDone ends the edit of a small change: it reads the declared risk ("Risk: ..."), raises it with
// the route.riskPaths that match the files changed since the base (never lowering it) and moves on to
// the affected tests. visual says the change is purely visual: with item 6 as the only item it does not
// escalate. It only works in the quick path.
func (h Hooks) QuickDone(ctx context.Context, dir, id, riskText string, visual bool) (domain.Feature, error) {
	f, err := h.routeTarget(ctx, dir, id)
	if err != nil {
		return domain.Feature{}, err
	}
	if f.State.Phase != domain.PhaseQuick {
		return domain.Feature{}, fmt.Errorf("feature %s is not in the quick path (state %s)", f.ID, f.State.Phase)
	}
	decl, err := route.ParseRisk(riskText)
	if err != nil {
		return domain.Feature{}, err
	}
	decl.Visual = decl.Visual && visual
	nf, _, err := h.advanceWith(ctx, f.ID, flow.Event{Kind: flow.QuickDone}, func(x *domain.Feature) error {
		if x.State.Phase != domain.PhaseQuick {
			return errors.New("the feature left the quick path")
		}
		d := decl
		d.Items = append([]domain.RiskItem(nil), decl.Items...)
		for _, it := range x.Risk.Items { // what is already there stays
			if !d.Has(it.N) {
				d.Items = append(d.Items, it)
				d.Visual = false
			}
		}
		if h.Changes != nil && h.RiskPaths != nil {
			if files, cerr := h.Changes.Changed(ctx, x.ProjectDir, x.Base); cerr == nil {
				d = route.RaiseByPaths(d, files, h.RiskPaths.Paths(x.ProjectDir))
			}
		}
		x.Risk = d
		return nil
	})
	if err != nil {
		return domain.Feature{}, err
	}
	return nf, nil
}
