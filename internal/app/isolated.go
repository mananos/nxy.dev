package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
	"github.com/mananos/nxy.dev/v2/internal/pricing"
	"github.com/mananos/nxy.dev/v2/internal/review"
)

const (
	// lensBudget is the most one lens may take, retry included: it fits the 600 s of the command.
	lensBudget = 9 * time.Minute
	// lensFirstTry is the most the first run of a lens may take; the retry gets what is left.
	lensFirstTry = 6 * time.Minute
)

// LensOutcome is where one lens stands after RunLenses.
type LensOutcome struct {
	Lens  string
	Saved bool
	// Fallback says why the lens goes to the nxy:reviewer agent; empty when it does not.
	Fallback string
	// Pending: the lens was neither saved nor given to the agent (a cancel, no quota or a store error).
	Pending bool
	// NoQuota: the run stopped for lack of quota; the caller asks what to do.
	NoQuota bool
	// Msg is what claude said when it ran out of quota.
	Msg string
}

// LensesResult is the outcome of RunLenses.
type LensesResult struct {
	// Engine is the one in force for the pending lenses.
	Engine string
	// Warning is the Spanish warning of the config (an invalid engine, model or effort).
	Warning  string
	Outcomes []LensOutcome
	Saved    int
	Total    int
}

// lensJob is one lens ready to run.
type lensJob struct {
	name, prompt, model, effort string
}

// RunLenses runs the pending lenses of a feature isolated (claude -p), in parallel, each with its
// own timeout, and saves every one as it ends through SaveReview. Saved lenses, the ones that went
// to the agent and the ones an agent took are skipped, so repeating it runs only what is missing.
func (h Hooks) RunLenses(ctx context.Context, featureID string) (LensesResult, error) {
	if h.Store == nil {
		return LensesResult{}, fmt.Errorf("no store")
	}
	f, err := h.Store.Feature(ctx, featureID)
	if err != nil {
		return LensesResult{}, fmt.Errorf("feature %s: %w", featureID, err)
	}
	if f.State.Phase != domain.PhaseReviewing {
		return LensesResult{}, fmt.Errorf("feature %s is not reviewing (state %s); next step %s", f.ID, f.State.Phase, f.Next.Label())
	}
	f = h.ensureReview(ctx, f)
	if f.Review == nil {
		return LensesResult{}, fmt.Errorf("feature %s has no review", f.ID)
	}
	_, warn := h.reviewEngine(f.ProjectDir)
	res := LensesResult{Engine: normEngine(f.Review.Engine), Warning: warn, Total: len(f.Review.Lenses)}
	if res.Engine != domain.EngineClaudeP || h.LensRunner == nil {
		res.Engine = domain.EngineAgent
		res.Saved = savedLenses(f.Review)
		return res, nil
	}
	role := strings.TrimPrefix(roleReviewer, "nxy:")
	if f.Review.Quick {
		role = strings.TrimPrefix(roleReviewerQuick, "nxy:")
	}
	model, effort, rwarn := h.lensRole(f.ProjectDir, role)
	if rwarn != "" {
		res.Warning = strings.Join(nonEmpty(res.Warning, rwarn), "; ")
	}
	var dirs []string
	for _, r := range f.RepoList() {
		d := repoDir(r)
		if d == "" {
			d = f.ProjectDir
		}
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	var jobs []lensJob
	for _, l := range f.Review.Lenses {
		if l.Saved || l.Dispatched || l.Fallback != "" {
			continue
		}
		lens, found := h.findLens(f, l.Name)
		if !found {
			continue
		}
		nf, diffs, mem := h.lensPacket(ctx, f, l.Name)
		f = nf
		jobs = append(jobs, lensJob{
			name:   l.Name,
			prompt: review.IsolatedPrompt(f, lens, diffs, dirs, mem),
			model:  model, effort: effort,
		})
	}
	outs := make([]LensOutcome, len(jobs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i] = h.runLens(ctx, &mu, f.ID, role, dirs, j)
		}()
	}
	wg.Wait()
	res.Outcomes = outs
	h.blockOnQuota(ctx, featureID, outs)
	if nf, err := h.Store.Feature(ctx, featureID); err == nil && nf.Review != nil {
		res.Saved, res.Total = savedLenses(nf.Review), len(nf.Review.Lenses)
	}
	return res, nil
}

// ClaimNext is for a command that prints the next step itself: it takes the Undelivered flag, so no
// hook repeats that step, and returns the feature as it stands.
func (h Hooks) ClaimNext(ctx context.Context, id string) (domain.Feature, error) {
	if h.Store == nil {
		return domain.Feature{}, fmt.Errorf("no store")
	}
	f, _, err := h.mutate(ctx, id, func(g *domain.Feature) bool {
		if !g.Undelivered {
			return false
		}
		g.Undelivered = false
		return true
	})
	return f, err
}

// blockOnQuota, once every lens ended, stops the review and asks when one ran out of quota. What the
// other lenses saved stays; a review that closed meanwhile is left alone.
func (h Hooks) blockOnQuota(ctx context.Context, id string, outs []LensOutcome) {
	msg, hit := "", false
	for _, o := range outs {
		if o.NoQuota {
			hit = true
			if msg == "" {
				msg = o.Msg
			}
		}
	}
	if !hit {
		return
	}
	_, _, _ = h.advanceSteps(ctx, id, func(g *domain.Feature) ([]flow.Event, error) {
		if g.State.Phase != domain.PhaseReviewing || g.Review == nil {
			return nil, errSkipEvent
		}
		g.Review.Blocked = msg
		return []flow.Event{{Kind: flow.ReviewBlocked}}, nil
	})
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// lensRole is the model and effort of a reviewer role: the config first, the frontmatter of the
// agent for what the config leaves empty.
func (h Hooks) lensRole(dir, role string) (model, effort, warn string) {
	if h.Roles != nil {
		model, effort, warn = h.Roles.Role(dir, role)
	}
	if (model == "" || effort == "") && h.RoleDefaults != nil {
		dm, de := h.RoleDefaults.Defaults(role)
		if model == "" {
			model = dm
		}
		if effort == "" {
			effort = de
		}
	}
	return model, effort, warn
}

// runLens runs one lens: the first try, and when the JSON does not validate one retry with the
// problems. mu serializes what touches the store.
func (h Hooks) runLens(ctx context.Context, mu *sync.Mutex, id, role string, dirs []string, j lensJob) LensOutcome {
	out := LensOutcome{Lens: j.name}
	start := time.Now()
	req := LensRequest{Prompt: j.prompt, System: review.IsolatedSystemPrompt, Model: j.model, Effort: j.effort, Repos: dirs, Timeout: lensFirstTry}
	var problems []string
	last := ""
	for try := 1; try <= 2; try++ {
		if try == 2 {
			left := lensBudget - time.Since(start)
			if left <= 0 {
				return h.lensFallback(ctx, mu, id, out, "timeout")
			}
			req.Timeout = left
			req.Prompt = j.prompt + "\n\n" + review.RetryPrompt(problems, last)
		}
		began := time.Now()
		rep, err := h.LensRunner.RunLens(ctx, req)
		if err != nil {
			var le *LensError
			if !errors.As(err, &le) || (le.Kind != LensNoClaude && le.Kind != LensNoLogin) {
				mu.Lock()
				h.recordFailedLensRun(ctx, id, role, j, try, began)
				mu.Unlock()
			}
			switch {
			case ctx.Err() != nil, errors.Is(err, context.Canceled), errors.As(err, &le) && le.Kind == LensCanceled:
				out.Pending = true
				return out
			case errors.As(err, &le) && le.Kind == LensNoQuota:
				out.Pending, out.NoQuota, out.Msg = true, true, le.Msg
				return out
			case errors.As(err, &le) && le.Kind == LensNoClaude:
				return h.lensFallback(ctx, mu, id, out, "claude no está instalado")
			case errors.As(err, &le) && le.Kind == LensNoLogin:
				return h.lensFallback(ctx, mu, id, out, "claude sin login")
			case errors.As(err, &le) && le.Kind == LensTimeout:
				return h.lensFallback(ctx, mu, id, out, "timeout")
			}
			return h.lensFallback(ctx, mu, id, out, "falló: "+err.Error())
		}
		mu.Lock()
		h.recordLensRun(ctx, id, role, j, try, began, rep)
		text := review.ExtractJSON(rep.Text)
		last = text
		problems = nil
		if _, derr := review.Decode(strings.NewReader(text)); derr != nil {
			problems = []string{derr.Error()}
		} else {
			sr, serr := h.SaveReview(ctx, id, j.name, strings.NewReader(text))
			switch {
			case serr != nil:
				mu.Unlock()
				out.Pending = true
				return out
			case len(sr.Problems) > 0:
				for _, p := range sr.Problems {
					problems = append(problems, p.String())
				}
			default:
				mu.Unlock()
				out.Saved = true
				return out
			}
		}
		mu.Unlock()
	}
	return h.lensFallback(ctx, mu, id, out, "JSON inválido tras el reintento")
}

// lensFallback marks the lens for the nxy:reviewer agent with the reason.
func (h Hooks) lensFallback(ctx context.Context, mu *sync.Mutex, id string, out LensOutcome, why string) LensOutcome {
	mu.Lock()
	defer mu.Unlock()
	_, ok, err := h.mutate(ctx, id, func(g *domain.Feature) bool {
		if g.State.Phase != domain.PhaseReviewing || g.Review == nil {
			return false
		}
		for i := range g.Review.Lenses {
			if l := &g.Review.Lenses[i]; l.Name == out.Lens && !l.Saved && !l.Dispatched {
				l.Fallback = why
				return true
			}
		}
		return false
	})
	if err != nil || !ok {
		out.Pending = true
		return out
	}
	out.Fallback = why
	return out
}

// recordFailedLensRun keeps one row for a run that started and failed: timeout, cancel, no quota or
// any other failure. It reported no usage, so the cost is unknown, not zero. It is not called for a
// run that never started (no claude, no login). The write ignores a cancel of ctx: a canceled run
// is recorded all the same. The caller holds mu.
func (h Hooks) recordFailedLensRun(ctx context.Context, id, role string, j lensJob, try int, began time.Time) {
	h.recordLensRun(context.WithoutCancel(ctx), id, role, j, try, began, LensReply{})
}

// recordLensRun keeps one row for a run that started, answered or not: its engine, the model that
// really answered, tokens and nxy's price. A run that failed has an empty reply: the requested
// model and no usage. No usage reported, or a model with no price, is an unknown cost; with 2 or
// more turns the usage is a sum, so the cost is an estimate. A write error never stops the review.
func (h Hooks) recordLensRun(ctx context.Context, id, role string, j lensJob, try int, began time.Time, rep LensReply) {
	if h.Runs == nil {
		return
	}
	model := rep.Model
	if model == "" {
		model = j.model
	}
	turns := rep.Turns
	if turns < 1 {
		turns = 1
	}
	run := domain.AgentRun{
		FeatureID: id,
		AgentID:   fmt.Sprintf("claude-p:%s:%d:%d", j.name, began.UnixMilli(), try),
		Role:      role,
		Model:     model,
		Effort:    j.effort,
		Calls:     turns,
		Engine:    domain.EngineClaudeP,
		StartedAt: began.UnixMilli(),
		EndedAt:   h.now().UnixMilli(),
	}
	if run.EndedAt < run.StartedAt {
		run.EndedAt = run.StartedAt
	}
	if rep.UsageKnown {
		u := rep.Usage
		run.TokensIn, run.TokensOut = int64(u.Input), int64(u.Output)
		run.CacheRead, run.CacheWrite = int64(u.CacheRead), int64(u.CacheWrite5m+u.CacheWrite1h)
		if c, ok := pricing.CostFor(model, u, nil); ok {
			run.CostUSD, run.CostEstimated = c, rep.Turns >= 2
		} else {
			run.CostUnknown = true
		}
	} else {
		run.CostUnknown = true
	}
	_ = h.Runs.RecordAgentRun(ctx, run)
}
