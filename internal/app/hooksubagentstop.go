package app

import (
	"context"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
	"github.com/mananos/nxy.dev/v2/internal/route"
)

// harvestRisk joins the `risk:` lines of an implementer's final reply to the risk of the feature: a
// union, never lower. A line that does not parse is ignored.
func (h Hooks) harvestRisk(ctx context.Context, f domain.Feature, ev HookEvent) {
	var got []domain.RiskItem
	declared := false
	for _, line := range strings.Split(ev.AgentResult, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 5 || !strings.EqualFold(line[:5], "risk:") {
			continue
		}
		if d, err := route.ParseRisk(line); err == nil {
			declared = true
			got = append(got, d.Items...)
		}
	}
	if !declared {
		return
	}
	_, _, _ = h.mutate(ctx, f.ID, func(g *domain.Feature) bool {
		changed := !g.Risk.Declared // "risk: none" is a declaration too
		for _, it := range got {
			if !g.Risk.Has(it.N) {
				g.Risk.Items = append(g.Risk.Items, it)
				changed = true
			}
		}
		if !changed {
			return false
		}
		g.Risk.Declared = true
		// A purely visual change stops being so once an item other than 6 joins it.
		g.Risk.Visual = g.Risk.Visual && len(g.Risk.Items) == 1 && g.Risk.Items[0].N == 6
		return true
	})
}

// subagentStop handles SubagentStop of a planner or implementer launched in the background: it
// clears the mark, leaves the result to be delivered to the main thread and applies what the
// return means (a planner without a saved plan retries or gives up; a batch is verified). A
// foreground subagent is ignored: its PostToolUse follows. It never blocks the subagent.
func (h Hooks) subagentStop(ctx context.Context, ev HookEvent) HookResponse {
	h.recordAgentRun(ctx, ev)
	if isReviewerRole(ev.AgentType) {
		return h.reviewerStop(ctx, ev)
	}
	role, known := roles[ev.AgentType]
	if !known {
		return HookResponse{}
	}
	f, ok := h.activeFeature(ctx, ev)
	if !ok {
		return HookResponse{}
	}
	if ev.AgentType == roleImplementer {
		h.harvest(ctx, f, ev)
		if f.State.Phase == domain.PhaseRunningBatch {
			h.harvestRisk(ctx, f, ev)
			h.implementerStop(ctx, ev, f)
			return HookResponse{}
		}
	}
	if _, in := role[f.State.Phase]; f.Background == "" && in {
		// It ended before its launch hook ran (or it is a foreground one, whose
		// PostToolUse clears this): remember it so a later async launch does not wait.
		_, _, _ = h.mutate(ctx, f.ID, func(g *domain.Feature) bool {
			if _, in := role[g.State.Phase]; g.Background != "" || !in {
				return false
			}
			g.Background = backgroundEnded
			return true
		})
		return HookResponse{}
	}
	if f.Background != ev.AgentType {
		return HookResponse{}
	}
	_, _, _ = h.advanceSteps(ctx, f.ID, func(g *domain.Feature) ([]flow.Event, error) {
		if g.Background != ev.AgentType {
			return nil, errSkipEvent // another hook handled it
		}
		g.Background = ""
		g.Undelivered = true
		returned, in := role[g.State.Phase]
		if !in {
			return nil, errSkipEvent
		}
		return h.withCandidates(g, returned(g)), nil
	})
	return HookResponse{}
}
