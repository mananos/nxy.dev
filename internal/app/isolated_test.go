package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/pricing"
)

// fakeLensRunner answers each isolated lens run with fn; barrier > 0 makes every call wait until that
// many are running at once (proves the lenses go in parallel).
type fakeLensRunner struct {
	mu      sync.Mutex
	reqs    []LensRequest
	lenses  []string
	n       map[string]int
	started int
	barrier int
	release chan struct{}
	fn      func(lens string, try int, req LensRequest) (LensReply, error)
}

func newLensRunner(fn func(lens string, try int, req LensRequest) (LensReply, error)) *fakeLensRunner {
	return &fakeLensRunner{n: map[string]int{}, release: make(chan struct{}), fn: fn}
}

func lensOf(prompt string) string {
	const key = `"lens" must be "`
	i := strings.Index(prompt, key)
	if i < 0 {
		return ""
	}
	rest := prompt[i+len(key):]
	return rest[:strings.Index(rest, `"`)]
}

func (f *fakeLensRunner) RunLens(_ context.Context, req LensRequest) (LensReply, error) {
	lens := lensOf(req.Prompt)
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.lenses = append(f.lenses, lens)
	f.n[lens]++
	try := f.n[lens]
	f.started++
	if f.barrier > 0 && f.started == f.barrier {
		close(f.release)
	}
	f.mu.Unlock()
	if f.barrier > 0 {
		select {
		case <-f.release:
		case <-time.After(2 * time.Second):
			return LensReply{}, errors.New("the lenses did not run in parallel")
		}
	}
	return f.fn(lens, try, req)
}

func (f *fakeLensRunner) ran() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.lenses...)
}

type lensRuns struct {
	mu   sync.Mutex
	rows []domain.AgentRun
}

func (r *lensRuns) RecordAgentRun(ctx context.Context, x domain.AgentRun) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, x)
	return nil
}

type fixedEngine struct{ engine, warn string }

func (e fixedEngine) Engine(string) (string, string) { return e.engine, e.warn }

type fakeDefaults map[string][2]string

func (d fakeDefaults) Defaults(role string) (string, string) { return d[role][0], d[role][1] }

const isoModel = "claude-sonnet-4-6"

func okReply(text string) LensReply {
	return LensReply{Text: text, Model: isoModel, Turns: 1, Usage: pricing.Usage{Input: 1000, Output: 500}, UsageKnown: true}
}

// answers gives each lens a valid reply; the contract lens and the others find nothing.
func answers(lens string, _ int, _ LensRequest) (LensReply, error) {
	if lens == "base" {
		return okReply(baseOK), nil
	}
	return okReply(`{"lens":"` + lens + `","findings":[]}`), nil
}

func isoHooks(runner *fakeLensRunner) (Hooks, *memStore, *lensRuns) {
	h, st := flowHooks(false)
	h.Exe = "/opt/nxy/nxy"
	runs := &lensRuns{}
	h.Runs = runs
	h.LensRunner = runner
	h.ReviewEngine = fixedEngine{engine: domain.EngineClaudeP}
	h.RoleDefaults = fakeDefaults{}
	return h, st, runs
}

func outcome(res LensesResult, lens string) LensOutcome {
	for _, o := range res.Outcomes {
		if o.Lens == lens {
			return o
		}
	}
	return LensOutcome{}
}

func lensState(st *memStore, id, lens string) domain.LensRun {
	for _, l := range st.feats[id].Review.Lenses {
		if l.Name == lens {
			return l
		}
	}
	return domain.LensRun{}
}

func TestRunLenses(t *testing.T) {
	ctx := context.Background()

	t.Run("parallel and one row per run", func(t *testing.T) {
		r := newLensRunner(answers)
		r.barrier = 3
		h, st, runs := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "api", "base", "contract")
		res, err := h.RunLenses(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if res.Engine != domain.EngineClaudeP {
			t.Errorf("engine = %q", res.Engine)
		}
		for _, l := range []string{"api", "base", "contract"} {
			if !outcome(res, l).Saved || !lensState(st, id, l).Saved {
				t.Errorf("%s not saved: %+v", l, res)
			}
		}
		if got := st.feats[id]; got.State.Phase == domain.PhaseReviewing {
			t.Errorf("the review did not close: %+v", got.State)
		}
		if len(runs.rows) != 3 {
			t.Fatalf("rows = %d", len(runs.rows))
		}
		seen := map[string]bool{}
		for _, row := range runs.rows {
			if seen[row.AgentID] {
				t.Errorf("repeated agent id %q", row.AgentID)
			}
			seen[row.AgentID] = true
			if row.Engine != domain.EngineClaudeP || row.Model != isoModel || row.Role != "reviewer" || row.FeatureID != id {
				t.Errorf("row = %+v", row)
			}
			if row.TokensIn != 1000 || row.TokensOut != 500 || row.CostUSD <= 0 || row.CostUnknown || row.CostEstimated {
				t.Errorf("tokens or cost = %+v", row)
			}
		}
		for _, req := range r.reqs {
			if req.Timeout != 6*time.Minute || len(req.Repos) != 1 || req.Repos[0] != "/p" || req.System == "" {
				t.Errorf("request = %+v", req)
			}
			if strings.Contains(req.Prompt, "review save") {
				t.Error("the isolated prompt asks to run nxy review save")
			}
		}
	})

	t.Run("repeat runs only the pending", func(t *testing.T) {
		r := newLensRunner(func(lens string, try int, req LensRequest) (LensReply, error) {
			if lens == "security" && try == 1 {
				return LensReply{}, &LensError{Kind: LensCanceled}
			}
			return answers(lens, try, req)
		})
		h, st, runs := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "api", "base", "security")
		res, err := h.RunLenses(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if o := outcome(res, "security"); !o.Pending || o.Fallback != "" {
			t.Errorf("security = %+v", o)
		}
		if s := lensState(st, id, "security"); s.Saved || s.Fallback != "" || s.Dispatched {
			t.Errorf("a cancel must leave the lens pending: %+v", s)
		}
		if len(runs.rows) != 3 || unknownRows(runs.rows) != 1 {
			t.Errorf("a canceled run has an unknown-cost row: %d", len(runs.rows))
		}
		before := len(r.ran())
		if _, err := h.RunLenses(ctx, id); err != nil {
			t.Fatal(err)
		}
		if got := r.ran()[before:]; len(got) != 1 || got[0] != "security" {
			t.Errorf("second run ran %v", got)
		}
		if st.feats[id].State.Phase == domain.PhaseReviewing {
			t.Error("the review did not close")
		}
		if _, err := h.RunLenses(ctx, id); err == nil && len(r.ran()) != before+1 {
			t.Error("a closed review ran lenses again")
		}
	})

	t.Run("invalid JSON retries once with the problems", func(t *testing.T) {
		r := newLensRunner(func(lens string, try int, req LensRequest) (LensReply, error) {
			if lens == "api" && try == 1 {
				return okReply(`{"lens":"api","extra":1,"findings":[]}`), nil
			}
			return answers(lens, try, req)
		})
		h, st, runs := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "api", "base")
		if _, err := h.RunLenses(ctx, id); err != nil {
			t.Fatal(err)
		}
		if !lensState(st, id, "api").Saved {
			t.Fatal("the retry did not save")
		}
		var api []LensRequest
		for _, req := range r.reqs {
			if lensOf(req.Prompt) == "api" {
				api = append(api, req)
			}
		}
		if len(api) != 2 {
			t.Fatalf("api ran %d times", len(api))
		}
		if !strings.Contains(api[1].Prompt, "rejected") || !strings.Contains(api[1].Prompt, "extra") {
			t.Errorf("the retry lacks the problems: %s", api[1].Prompt)
		}
		if api[0].Timeout != 6*time.Minute || api[1].Timeout <= 0 || api[1].Timeout > 9*time.Minute {
			t.Errorf("timeouts = %v %v", api[0].Timeout, api[1].Timeout)
		}
		if len(runs.rows) != 3 {
			t.Errorf("one row per try: %d", len(runs.rows))
		}
	})

	t.Run("each failure goes to the agent", func(t *testing.T) {
		r := newLensRunner(func(lens string, try int, req LensRequest) (LensReply, error) {
			switch lens {
			case "api":
				return okReply(`not json`), nil
			case "security":
				return LensReply{}, &LensError{Kind: LensTimeout}
			case "perf":
				return LensReply{}, &LensError{Kind: LensNoLogin}
			case "ui":
				return LensReply{}, &LensError{Kind: LensNoClaude}
			case "docs":
				return LensReply{}, errors.New("boom")
			case "money":
				return LensReply{}, &LensError{Kind: LensNoQuota}
			}
			return answers(lens, try, req)
		})
		h, st, runs := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "base", "api", "security", "perf", "ui", "docs", "money")
		res, err := h.RunLenses(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !lensState(st, id, "base").Saved {
			t.Error("base must be saved")
		}
		for _, l := range []string{"api", "security", "perf", "ui", "docs"} {
			s := lensState(st, id, l)
			if s.Saved || s.Dispatched || s.Fallback == "" || outcome(res, l).Fallback != s.Fallback {
				t.Errorf("%s = %+v / %+v", l, s, outcome(res, l))
			}
		}
		if n := 0; true {
			for _, l := range r.ran() {
				if l == "api" {
					n++
				}
			}
			if n != 2 {
				t.Errorf("api ran %d times", n)
			}
		}
		if o := outcome(res, "money"); !o.NoQuota || !o.Pending || lensState(st, id, "money").Fallback != "" {
			t.Errorf("no quota must ask and stay pending: %+v", o)
		}
		if len(runs.rows) != 1+2+3 || unknownRows(runs.rows) != 3 {
			t.Errorf("failed runs that started have an unknown-cost row, no claude or no login none: %d", len(runs.rows))
		}
		if st.feats[id].State.Phase != domain.PhaseReviewBlocked {
			t.Error("no quota must stop the review and ask")
		}
	})

	t.Run("the agent after a fallback closes the review", func(t *testing.T) {
		r := newLensRunner(func(lens string, try int, req LensRequest) (LensReply, error) {
			if lens == "api" {
				return LensReply{}, &LensError{Kind: LensTimeout}
			}
			return answers(lens, try, req)
		})
		h, st, _ := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "base", "api")
		if _, err := h.RunLenses(ctx, id); err != nil {
			t.Fatal(err)
		}
		if st.feats[id].State.Phase != domain.PhaseReviewing {
			t.Fatal("closed with a lens missing")
		}
		ev := agentEv("PreToolUse", roleReviewer)
		ev.AgentPrompt = "feature " + id + " review api"
		if resp := h.Handle(ctx, ev); resp.Deny != "" || resp.Prompt == "" {
			t.Fatalf("agent dispatch = %+v", resp)
		}
		h.Handle(ctx, reviewerStopEv(roleReviewer, "a1"))
		if st.feats[id].State.Phase == domain.PhaseReviewing {
			t.Errorf("the review did not close: %+v", st.feats[id].Review)
		}
	})

	t.Run("a cancel leaves everything pending", func(t *testing.T) {
		r := newLensRunner(func(string, int, LensRequest) (LensReply, error) {
			return LensReply{}, context.Canceled
		})
		h, st, runs := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "base", "api")
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := h.RunLenses(cctx, id); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		for _, l := range []string{"base", "api"} {
			if s := lensState(st, id, l); s.Saved || s.Fallback != "" || s.Dispatched {
				t.Errorf("%s = %+v", l, s)
			}
		}
		if len(runs.rows) != 2 || unknownRows(runs.rows) != 2 {
			t.Errorf("rows = %d", len(runs.rows))
		}
	})

	t.Run("role config over frontmatter, quick included", func(t *testing.T) {
		r := newLensRunner(answers)
		h, st, _ := isoHooks(r)
		h.Roles = fakeRoles{"reviewer-quick": {"opus", ""}}
		h.RoleDefaults = fakeDefaults{"reviewer-quick": {"haiku", "low"}, "reviewer": {"sonnet", "medium"}}
		id := reviewingFeature(t, h, st, true, "base")
		if _, err := h.RunLenses(ctx, id); err != nil {
			t.Fatal(err)
		}
		if req := r.reqs[0]; req.Model != "opus" || req.Effort != "low" {
			t.Errorf("quick request = %+v", req)
		}
		h2, st2, runs2 := isoHooks(newLensRunner(answers))
		h2.RoleDefaults = fakeDefaults{"reviewer": {"sonnet", "medium"}}
		id2 := reviewingFeature(t, h2, st2, false, "base")
		if _, err := h2.RunLenses(ctx, id2); err != nil {
			t.Fatal(err)
		}
		if req := h2.LensRunner.(*fakeLensRunner).reqs[0]; req.Model != "sonnet" || req.Effort != "medium" {
			t.Errorf("full request = %+v", req)
		}
		if row := runs2.rows[0]; row.Effort != "medium" || row.Role != "reviewer" {
			t.Errorf("row = %+v", row)
		}
	})

	t.Run("no usage is an unknown cost and 2 turns estimate it", func(t *testing.T) {
		r := newLensRunner(func(lens string, try int, req LensRequest) (LensReply, error) {
			rep, _ := answers(lens, try, req)
			if lens == "api" {
				rep.UsageKnown = false
				rep.Usage = pricing.Usage{}
			} else {
				rep.Turns = 3
			}
			return rep, nil
		})
		h, st, runs := isoHooks(r)
		id := reviewingFeature(t, h, st, false, "base", "api")
		if _, err := h.RunLenses(ctx, id); err != nil {
			t.Fatal(err)
		}
		for _, row := range runs.rows {
			if strings.Contains(row.AgentID, "api") {
				if !row.CostUnknown || row.CostUSD != 0 {
					t.Errorf("api = %+v", row)
				}
			} else if row.CostUnknown || !row.CostEstimated || row.Calls != 3 {
				t.Errorf("base = %+v", row)
			}
		}
	})

	t.Run("the engine of the pending lenses follows the config", func(t *testing.T) {
		r := newLensRunner(answers)
		h, st, _ := isoHooks(r)
		h.ReviewEngine = fixedEngine{engine: domain.EngineAgent}
		id := reviewingFeature(t, h, st, false, "base")
		res, err := h.RunLenses(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if res.Engine != domain.EngineAgent || len(r.ran()) != 0 {
			t.Errorf("agent engine ran lenses: %+v %v", res, r.ran())
		}
		h.ReviewEngine = fixedEngine{engine: domain.EngineClaudeP, warn: "valor inválido"}
		res, err = h.RunLenses(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if res.Engine != domain.EngineClaudeP || res.Warning != "valor inválido" || !outcome(res, "base").Saved {
			t.Errorf("after the change = %+v", res)
		}
	})
}

// unknownRows counts the rows of a run with no usage: an unknown cost, never a zero.
func unknownRows(rows []domain.AgentRun) int {
	n := 0
	for _, r := range rows {
		if r.CostUnknown && r.CostUSD == 0 && r.Engine == domain.EngineClaudeP {
			n++
		}
	}
	return n
}
