package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/design"
	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
	"github.com/mananos/nxy.dev/v2/internal/plan"
	"github.com/mananos/nxy.dev/v2/internal/repos"
)

// SaveResult is the outcome of SavePlan: Problems when the plan was refused (nothing stored),
// otherwise Rev is the stored revision.
type SaveResult struct {
	Problems []plan.Problem
	Rev      int
	// Blocked is the line for the planner when the plan was not saved because a repo's checkout is
	// held by another feature (nothing is stored but the plan waiting for the answer).
	Blocked string
}

// SavePlan decodes and validates the planner's JSON and stores it, moving the feature on.
// An invalid plan leaves the store untouched.
func (h Hooks) SavePlan(ctx context.Context, featureID string, r io.Reader) (SaveResult, error) {
	if h.Store == nil {
		return SaveResult{}, fmt.Errorf("no store")
	}
	f, err := h.Store.Feature(ctx, featureID)
	if err != nil {
		return SaveResult{}, fmt.Errorf("feature %s: %w", featureID, err)
	}
	if f.State.Phase != domain.PhasePlanning {
		return SaveResult{}, notPlanning(f)
	}
	p, err := plan.Decode(r)
	if err != nil {
		return SaveResult{}, err
	}
	// A plan that extends a finished one keeps the done batches as they were stored.
	// Done batches are found by N, pending ones are kept or replaced with a reason.
	replan := f.Plan != nil && plan.Ran(f)
	if replan {
		if probs := mergeReplan(f, &p); len(probs) > 0 {
			return SaveResult{Problems: probs}, nil
		}
	} else if len(p.Replaced) > 0 {
		return SaveResult{Problems: []plan.Problem{{Where: "replaced", Msg: "only a replan replaces batches; this plan has nothing running yet"}}}, nil
	}
	rs, probs := h.resolvePlanRepos(f, &p)
	if len(probs) > 0 {
		return SaveResult{Problems: probs}, nil
	}
	names := planRepoNames(rs)
	valid := plan.Validate
	if replan {
		valid = plan.ValidateExtended
	}
	probs = append(plan.ValidateRepos(p, names), valid(p)...)
	if len(probs) > 0 {
		return SaveResult{Problems: probs}, nil
	}
	if probs := h.checkD2(ctx, "d2", p.D2); len(probs) > 0 {
		return SaveResult{Problems: probs}, nil
	}
	tagBatchRepos(&p, names)
	if probs := h.checkAccepts(ctx, f, p, rs, replan); len(probs) > 0 {
		return SaveResult{Problems: probs}, nil
	}
	if f.Mode == domain.ModeEngineer {
		d := f.Design
		if d == nil {
			d = &domain.Design{}
		}
		if probs := design.CheckPlan(d, p, len(f.ChangeNotes) > 0); len(probs) > 0 {
			return SaveResult{Problems: probs}, nil
		}
		design.Merge(d, &p)
	}
	// The repo's own runners run commands: the user sees them at the checkpoint (nxy sets them,
	// whatever the planner wrote).
	dirs := []string{f.ProjectDir}
	if len(rs) > 0 {
		dirs = nil
		for _, r := range rs {
			dirs = append(dirs, r.Root)
		}
	}
	h.planRunners(dirs, &p)
	// nxy raises each batch's risk by what its files show (security, database, API).
	if len(rs) > 0 {
		h.raiseRepoRisk(&p, rs)
	} else {
		h.raisePlanRisk(f.ProjectDir, &p)
	}

	// The repos the feature works in and the checkouts it holds: the session folder's if it holds
	// it (the home), plus each repo's.
	var frs []domain.FeatureRepo
	var cnames, checkouts []string
	if len(rs) > 0 {
		for _, r := range rs {
			co := r.Root
			key := r.Root
			if h.Repos != nil {
				co, key = h.Repos.Checkout(r.Root), h.Repos.Key(r.Root)
			}
			frs = append(frs, domain.FeatureRepo{Name: r.Name, Key: key, Root: r.Root, Checkout: co, Role: r.Role})
			cnames = append(cnames, r.Name)
			checkouts = append(checkouts, co)
		}
	} else {
		co := f.ProjectDir
		if h.Repos != nil {
			co = h.Repos.Checkout(f.ProjectDir)
		}
		name := repos.Names([]string{f.ProjectDir}, runtime.GOOS == "windows")[f.ProjectDir]
		cnames, checkouts = []string{name}, []string{co}
	}
	holds := planHolds(f, len(rs) > 0, checkouts)
	if f.InWorktree && f.Home != "" {
		// the feature works in its own worktree: the busy folder is not held nor a clash
		holds = slices.DeleteFunc(holds, func(co string) bool { return co == f.Home })
		var ns, cs []string
		for i, co := range checkouts {
			if co != f.Home {
				ns, cs = append(ns, cnames[i]), append(cs, co)
			}
		}
		cnames, checkouts = ns, cs
	}

	block := func(cs []domain.RepoClash) (SaveResult, error) {
		_, applied, err := h.mutate(ctx, featureID, func(g *domain.Feature) bool {
			if g.State.Phase != domain.PhasePlanning {
				return false
			}
			g.PendingPlan = &p
			g.Clash = cs
			g.Repos = frs
			return true
		})
		if err != nil {
			return SaveResult{}, err
		}
		if !applied {
			return SaveResult{}, notPlanning(f)
		}
		return SaveResult{Blocked: clashLine(cs)}, nil
	}
	if cs := h.planClashes(ctx, f, cnames, checkouts); len(cs) > 0 {
		return block(cs)
	}
	ev := flow.Event{Kind: flow.PlanSaved, Questions: len(p.Questions) > 0, NoTests: p.NoTests, Batches: len(p.Batches), Steps: plan.Steps(p)}
	nf, _, err := h.advanceWith(ctx, featureID, ev, func(f *domain.Feature) error {
		if f.State.Phase != domain.PhasePlanning {
			return notPlanning(*f)
		}
		f.Plan = &p
		f.PlanRev++
		f.ChangeNow = 0
		f.Repos = frs
		f.Holds = holds
		f.PendingPlan, f.Clash = nil, nil
		return nil
	})
	if errors.Is(err, ErrActiveFeature) {
		// another feature took a checkout between the check and the store: same as a clash
		if cs := h.planClashes(ctx, f, cnames, checkouts); len(cs) > 0 {
			return block(cs)
		}
	}
	if err != nil {
		return SaveResult{}, err
	}
	return SaveResult{Rev: nf.PlanRev}, nil
}

// mergeReplan rebuilds p.Batches of a replan from the stored plan: done and pending batches stay as
// stored (found by N), a pending one missing must be in p.Replaced with its why, and new batches
// are numbered after the stored max. The plan needs a new batch or a replaced one.
func mergeReplan(f domain.Feature, p *domain.Plan) []plan.Problem {
	var probs []plan.Problem
	bad := func(where, format string, a ...any) {
		probs = append(probs, plan.Problem{Where: where, Msg: fmt.Sprintf(format, a...)})
	}
	isDone := map[int]bool{}
	for _, b := range plan.DoneBatches(f) {
		isDone[b.N] = true
	}
	pending := map[int]domain.Batch{}
	for _, b := range plan.PendingBatches(f) {
		pending[b.N] = b
	}
	maxN := plan.MaxN(f.Plan)

	replaced := map[int]bool{}
	var reps []domain.Replaced
	for _, r := range p.Replaced {
		w := fmt.Sprintf("replaced %d", r.N)
		b, ok := pending[r.N]
		switch {
		case replaced[r.N]:
			bad(w, "listed twice")
		case isDone[r.N]:
			bad(w, "batch %d is done and stays as it is", r.N)
		case !ok:
			bad(w, "batch %d is not a pending batch of the plan", r.N)
		case strings.TrimSpace(r.Why) == "":
			bad(w, "needs why: the reason it is replaced")
		default:
			reps = append(reps, domain.Replaced{N: r.N, Why: r.Why, Title: b.Title})
		}
		replaced[r.N] = true
	}

	byN := map[int]bool{}
	var out []domain.Batch
	added := 0
	for _, b := range p.Batches {
		if byN[b.N] {
			bad(fmt.Sprintf("batch %d", b.N), "listed twice")
			continue
		}
		byN[b.N] = true
		if old, ok := f.Plan.Batch(b.N); ok {
			if replaced[b.N] {
				bad(fmt.Sprintf("batch %d", b.N), "is in replaced: a new batch takes a new number after %d", maxN)
				continue
			}
			out = append(out, old)
			continue
		}
		if b.N <= maxN {
			bad(fmt.Sprintf("batch %d", b.N), "is new: new batches are numbered after %d", maxN)
			continue
		}
		added++
		out = append(out, b)
	}
	for n := range isDone {
		if !byN[n] {
			old, _ := f.Plan.Batch(n)
			out = append(out, old)
		}
	}
	for _, b := range f.Plan.Batches {
		if _, ok := pending[b.N]; ok && !byN[b.N] && !replaced[b.N] {
			bad(fmt.Sprintf("batch %d", b.N), "is pending and missing: keep it or list it in replaced with why")
		}
	}
	if len(probs) == 0 && added == 0 && len(reps) == 0 {
		bad("batches", "add at least one new batch (numbered after %d) or replace a pending one", maxN)
	}
	if len(probs) > 0 {
		return probs
	}
	slices.SortFunc(out, func(a, b domain.Batch) int { return a.N - b.N })
	p.Batches, p.Replaced = out, reps
	return nil
}

// planHolds is the checkouts a feature holds once its plan is saved: with declared repos the home
// folder if it holds it, plus the checkout of each repo.
func planHolds(f domain.Feature, declared bool, checkouts []string) []string {
	var holds []string
	if declared && f.Home != "" && slices.Contains(f.Holds, f.Home) {
		holds = []string{f.Home}
	}
	for _, co := range checkouts {
		if !slices.Contains(holds, co) {
			holds = append(holds, co)
		}
	}
	return holds
}

// SaveGaps is `plan gaps`: the planner of an engineer feature found holes in the design. They
// come back as open forks and the feature returns to Diseñando. Invalid input leaves the store untouched.
func (h Hooks) SaveGaps(ctx context.Context, featureID string, r io.Reader) (DesignResult, error) {
	if h.Store == nil {
		return DesignResult{}, fmt.Errorf("no store")
	}
	f, err := h.Store.Feature(ctx, featureID)
	if err != nil {
		return DesignResult{}, fmt.Errorf("feature %s: %w", featureID, err)
	}
	if f.State.Phase != domain.PhasePlanning {
		return DesignResult{}, notPlanning(f)
	}
	if f.Mode != domain.ModeEngineer {
		return DesignResult{}, fmt.Errorf("feature %s is not an engineer feature: it has no design to go back to", f.ID)
	}
	titles, err := design.DecodeGaps(r)
	if err != nil {
		return DesignResult{}, err
	}
	if probs := design.ValidateGaps(titles); len(probs) > 0 {
		return DesignResult{Problems: probs}, nil
	}
	nf, _, err := h.advanceWith(ctx, featureID, flow.Event{Kind: flow.GapsFound}, func(g *domain.Feature) error {
		if g.State.Phase != domain.PhasePlanning {
			return notPlanning(*g)
		}
		src := g.Design
		if src == nil {
			src = &domain.Design{}
		}
		d := cloneDesign(src)
		design.AddGaps(&d, titles)
		g.Design = &d
		return nil
	})
	if err != nil {
		return DesignResult{}, err
	}
	return DesignResult{Feature: nf}, nil
}

func notPlanning(f domain.Feature) error {
	return fmt.Errorf("feature %s is not planning (state %s); next step %s", f.ID, f.State.Phase, f.Next.Label())
}

// checkAccepts probes the executables of the Accept of every batch not done, in the folder of its repo.
func (h Hooks) checkAccepts(ctx context.Context, f domain.Feature, p domain.Plan, rs []planRepo, replan bool) []plan.Problem {
	if h.Probe == nil {
		return nil
	}
	done := map[int]bool{}
	if replan {
		for _, b := range plan.DoneBatches(f) {
			done[b.N] = true
		}
	}
	var probs []plan.Problem
	for _, b := range p.Batches {
		if done[b.N] || strings.TrimSpace(b.Test.Accept) == "" {
			continue
		}
		dir := f.ProjectDir
		for _, r := range rs {
			if r.Name == b.Repo {
				dir = r.Root
			}
		}
		var ms []string
		for _, m := range h.Probe.Missing(ctx, dir, b.Test.Accept) {
			ms = append(ms, m.String())
		}
		if len(ms) > 0 {
			probs = append(probs, plan.Problem{Where: fmt.Sprintf("batch %d test.accept", b.N), Msg: strings.Join(ms, "; ")})
		}
	}
	return probs
}
