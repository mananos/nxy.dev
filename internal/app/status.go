package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// StatusView is what `nxy status` shows; the zero value means no active feature.
type StatusView struct {
	FeatureID string
	Request   string
	Public    domain.Public
	Phase     string
	Next      string
	PlanRev   int
	Progress  string   // "lote N de M" while batches run
	Failure   string   // what failed last, empty when nothing did
	Decisions []string // decisions of the plan and the design
	Repos     []string // "name → branch (checkout)" once the repos have a branch
	Paused    bool
	Route     string   // "rápido (motivo)" or "completo (motivo)"; empty before the path is chosen
	Risk      string   // the risk items, or "ninguno"; empty until declared
	Queued    []string // /nxy:change texts waiting for the batches, in arrival order
}

// RepoLines is one line per repo of the feature that already has a branch: "name → branch (checkout)".
// A feature without repos or branches gives none.
func RepoLines(f domain.Feature) []string {
	var out []string
	for _, r := range f.Repos {
		if r.Branch == "" {
			continue
		}
		dir := r.Checkout
		if dir == "" {
			dir = r.Root
		}
		name := r.Name
		if name == "" {
			name = "repo"
		}
		out = append(out, name+" → "+r.Branch+" ("+dir+")")
	}
	return out
}

// Status describes the active feature of the repo dir belongs to.
func (h Hooks) Status(ctx context.Context, dir string) (StatusView, error) {
	f, ok, err := h.activeIn(ctx, dir)
	if err != nil || !ok {
		return StatusView{}, err
	}
	first, _, _ := strings.Cut(f.Request, "\n")
	return StatusView{
		FeatureID: f.ID,
		Request:   strings.TrimSpace(first),
		Public:    f.State.Phase.Public(),
		Phase:     f.State.Phase.Label(),
		Next:      nextSituation(f),
		PlanRev:   f.PlanRev,
		Progress:  batchProgress(f),
		Failure:   lastFailure(f),
		Decisions: featureDecisions(f),
		Repos:     RepoLines(f),
		Paused:    f.Paused,
		Route:     routeLine(f),
		Risk:      riskLine(f.Risk),
		Queued:    append([]string(nil), f.QueuedChanges...),
	}, nil
}

// routeLine is the path of the feature for `nxy status`.
func routeLine(f domain.Feature) string {
	var s string
	switch f.Route {
	case domain.RouteSmall:
		s = "rápido"
	case domain.RouteLarge:
		s = "completo"
	default:
		return ""
	}
	if f.RouteWhy != "" {
		s += " (" + f.RouteWhy + ")"
	}
	return s
}

// riskLine is the risk of the feature for `nxy status`; empty when nothing was declared or raised.
func riskLine(r domain.RiskDecl) string {
	if !r.Declared && len(r.Items) == 0 {
		return ""
	}
	if len(r.Items) == 0 {
		return "ninguno"
	}
	var parts []string
	for _, it := range r.Items {
		p := fmt.Sprintf("ítem %d", it.N)
		if it.Why != "" {
			p += " (" + it.Why + ")"
		}
		if it.Raised {
			p += " subido por nxy"
		}
		parts = append(parts, p)
	}
	s := strings.Join(parts, "; ")
	if r.Visual {
		s += "; visual: ningún test lo cubre, mirálo"
	}
	return s
}

// nextSituation says what comes next for the user: the main-thread step when there is one,
// otherwise what the feature is doing, never an empty string.
func nextSituation(f domain.Feature) string {
	if l := f.Next.Label(); l != "" && f.Next.MainThread() {
		return l
	}
	if l := f.State.Phase.Label(); l != "" {
		return "nada para el hilo principal (" + l + ")"
	}
	return "nada para el hilo principal"
}

// activeIn is the active feature of the repo dir belongs to.
func (h Hooks) activeIn(ctx context.Context, dir string) (domain.Feature, bool, error) {
	if h.Store == nil || h.Repos == nil {
		return domain.Feature{}, false, nil
	}
	f, ok := h.featureFor(ctx, HookEvent{ProjectDir: dir})
	return f, ok, nil
}
