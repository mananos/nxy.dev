package app

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/design"
	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

func validPlan() domain.Plan {
	return domain.Plan{
		Title:    "Flag",
		Criteria: []domain.Criterion{{ID: "R1", Text: "adds the flag", Test: domain.TestTDD}},
		Batches: []domain.Batch{{
			N: 1, Title: "flag", Covers: []string{"R1"},
			Change: []domain.Change{{At: "cmd/main.go:10", What: "parse the flag"}},
			Test:   domain.BatchTest{Kind: domain.BatchTestNew, Name: "TestFlag", Accept: "go test ./cmd/"},
			Risk:   domain.RiskLow,
		}},
	}
}

func planReader(t *testing.T, p domain.Plan) *bytes.Reader {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

func startedFeature(t *testing.T, h Hooks, request string) domain.Feature {
	t.Helper()
	r := h.Handle(context.Background(), prompt("/nxy:feature "+request))
	if r.Next == nil {
		t.Fatalf("not started: %+v", r)
	}
	return routedLarge(t, h, r.Next.Feature)
}

// routedLarge takes a feature that starts at the routing step down the large path (planning).
func routedLarge(t *testing.T, h Hooks, f domain.Feature) domain.Feature {
	t.Helper()
	nf, err := h.ChooseRoute(context.Background(), f.ProjectDir, f.ID, false, "test")
	if err != nil {
		t.Fatalf("route large: %v", err)
	}
	return nf
}

func agentEv(name, sub string) HookEvent {
	return HookEvent{Name: name, Tool: "Agent", Subagent: sub, ProjectDir: "/p", Cwd: "/p"}
}

// planningEngineer returns an engineer feature whose design is closed (rule R1 "r", one decision,
// one delegated fork) and that waits for the planner.
func planningEngineer(t *testing.T) (Hooks, *memStore, string) {
	t.Helper()
	h, st, id := engineerFeature(t)
	ctx := context.Background()
	_, _ = h.SaveAgenda(ctx, id, strings.NewReader(`{"forks":["a","b"]}`))
	_, _ = h.ProposeDecision(ctx, id, strings.NewReader(`{"fork":"B1","text":"x","why":"y","scope":"task"}`))
	answer(h, design.ProposeQuestion(id, 1), design.LabelSave)
	if res, err := h.ProposeClose(ctx, id, strings.NewReader(`{"criteria":[{"id":"R1","text":"r"}],"delegate":true}`)); err != nil || len(res.Problems) > 0 {
		t.Fatalf("close: %+v %v", res, err)
	}
	answer(h, design.CloseQuestion(id), design.LabelClose)
	if st.feats[id].State.Phase != domain.PhasePlanning {
		t.Fatalf("phase = %s", st.feats[id].State.Phase)
	}
	return h, st, id
}

func TestSavePlanEngineerMergesDecisions(t *testing.T) {
	h, st, id := planningEngineer(t)
	p := validPlan()
	p.Criteria[0].Text = "r"
	p.Decisions = []domain.Decision{{Scope: domain.ScopeTask, Text: "pick z", Fork: "B2"}}
	res, err := h.SavePlan(context.Background(), id, planReader(t, p))
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	ds := st.feats[id].Plan.Decisions
	if len(ds) != 2 || ds[0].ID != "D1" || ds[0].Why != "y" || ds[1].By != domain.ByPlanner || ds[1].ID != "D2" {
		t.Errorf("decisions = %+v", ds)
	}
}

func TestSavePlanEngineerRejects(t *testing.T) {
	h, st, id := planningEngineer(t)
	changed := validPlan()
	changed.Criteria[0].Text = "other"
	if res, _ := h.SavePlan(context.Background(), id, planReader(t, changed)); len(res.Problems) == 0 {
		t.Error("changed rule accepted")
	}
	asks := validPlan()
	asks.Criteria[0].Text = "r"
	asks.Questions = []domain.Question{{Question: "q?", Header: "h", Options: []domain.Option{{Label: "a", Recommended: true}, {Label: "b"}}}}
	if res, _ := h.SavePlan(context.Background(), id, planReader(t, asks)); len(res.Problems) == 0 {
		t.Error("questions accepted")
	}
	own := validPlan()
	own.Criteria[0].Text = "r"
	own.Decisions = []domain.Decision{{Scope: domain.ScopeTask, Text: "pick", Fork: "B1"}}
	if res, _ := h.SavePlan(context.Background(), id, planReader(t, own)); len(res.Problems) == 0 {
		t.Error("decision on a decided fork accepted")
	}
	forged := validPlan()
	forged.Criteria[0].Text = "r"
	forged.Decisions = []domain.Decision{{ID: "D9", Scope: domain.ScopeTask, Text: "pick", Fork: "B2"}}
	if res, _ := h.SavePlan(context.Background(), id, planReader(t, forged)); len(res.Problems) == 0 {
		t.Error("decision with id accepted")
	}
	if st.feats[id].Plan != nil {
		t.Error("a refused plan was stored")
	}
}

func TestSavePlanEngineerCriterionFromNote(t *testing.T) {
	h, st, id := planningEngineer(t)
	ctx := context.Background()
	two := validPlan()
	two.Criteria[0].Text = "r"
	two.Criteria = append(two.Criteria, domain.Criterion{ID: "R2", Text: "new one", Test: domain.TestTDD})
	two.Batches[0].Covers = []string{"R1", "R2"}
	if res, _ := h.SavePlan(ctx, id, planReader(t, two)); len(res.Problems) == 0 {
		t.Fatal("extra criterion without a note accepted")
	}
	f := st.feats[id]
	f.ChangeNotes = []string{"add a criterion: new one"}
	st.feats[id] = f
	res, err := h.SavePlan(ctx, id, planReader(t, two))
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	f = st.feats[id]
	if f.Plan == nil || len(f.Plan.Criteria) != 2 {
		t.Fatalf("plan = %+v", f.Plan)
	}
	h.Handle(ctx, askPost(f, plan.ApprovalQuestion(id, f.PlanRev), plan.Approve))
	cs := st.feats[id].Design.Criteria
	if len(cs) != 2 || cs[1].ID != "R2" || cs[1].Text != "new one" {
		t.Errorf("design criteria = %+v", cs)
	}
}

func TestSaveGapsBackToDesigning(t *testing.T) {
	h, st, id := planningEngineer(t)
	if res, _ := h.SaveGaps(context.Background(), id, strings.NewReader(`{"gaps":[]}`)); len(res.Problems) == 0 {
		t.Error("empty gaps accepted")
	}
	res, err := h.SaveGaps(context.Background(), id, strings.NewReader(`{"gaps":["where does the cache live?"]}`))
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	f := st.feats[id]
	last := f.Design.Agenda[len(f.Design.Agenda)-1]
	if f.State.Phase != domain.PhaseDesigning || f.Design.Closed || last.ID != "B3" || last.Source != domain.SourcePlanner || last.Status != domain.ForkOpen {
		t.Errorf("feature = %+v", f)
	}
	if _, err := h.SaveGaps(context.Background(), id, strings.NewReader(`{"gaps":["x"]}`)); err == nil {
		t.Error("gaps outside planning accepted")
	}
}

func TestPlannerPromptEngineerHasNoConversation(t *testing.T) {
	_, st, id := planningEngineer(t)
	f := st.feats[id]
	f.Design.Refs = []string{"usá este ejemplo"}
	p := plan.PlannerPrompt(f, "/bin/nxy", "")
	for _, want := range []string{"D1", "R1: r", "usá este ejemplo", "plan gaps", "B2: b"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(p, "Answers to your earlier questions") || strings.Contains(p, "Ask a question only") {
		t.Error("engineer prompt has the delegate flow")
	}
}

func TestSavePlanInvalidLeavesStoreUntouched(t *testing.T) {
	h, st := flowHooks(false)
	f := startedFeature(t, h, "go")
	before := st.feats[f.ID]
	v := st.version[f.ID]
	bad := validPlan()
	bad.Title = ""
	res, err := h.SavePlan(context.Background(), f.ID, planReader(t, bad))
	if err != nil || len(res.Problems) == 0 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if got := st.feats[f.ID]; !reflect.DeepEqual(got.State, before.State) || got.Plan != nil || got.PlanRev != 0 || st.version[f.ID] != v {
		t.Errorf("store changed: %+v", got)
	}
}

func TestSavePlanValidGoesToApproval(t *testing.T) {
	h, st := flowHooks(false)
	f := startedFeature(t, h, "go")
	res, err := h.SavePlan(context.Background(), f.ID, planReader(t, validPlan()))
	if err != nil || len(res.Problems) != 0 || res.Rev != 1 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseApproval || got.PlanRev != 1 || got.Plan == nil || got.Next.Kind != domain.AskApproval {
		t.Errorf("feature = %+v", got)
	}
}

func TestSavePlanD2(t *testing.T) {
	ctx := context.Background()
	ok := validPlan()
	ok.D2 = "a -> b\nb -> c"
	h, st := flowHooks(false)
	f := startedFeature(t, h, "go")
	res, err := h.SavePlan(ctx, f.ID, planReader(t, ok))
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if got := st.feats[f.ID].Plan; got == nil || got.D2 != ok.D2 {
		t.Errorf("plan = %+v", got)
	}

	fenced := validPlan()
	fenced.D2 = "a -> b\n```\nc"
	long := validPlan()
	long.D2 = strings.TrimSuffix(strings.Repeat("a -> b\n", 61), "\n")
	bad := validPlan()
	bad.D2 = "a -> b"
	for name, c := range map[string]struct {
		p   domain.Plan
		bad bool
	}{"fences": {fenced, false}, "long": {long, false}, "port": {bad, true}} {
		h, st := flowHooks(false)
		if c.bad {
			h.D2 = badD2{}
		}
		f := startedFeature(t, h, "go")
		before := st.feats[f.ID]
		res, err := h.SavePlan(ctx, f.ID, planReader(t, c.p))
		if err != nil || len(res.Problems) == 0 {
			t.Fatalf("%s: res = %+v err = %v", name, res, err)
		}
		found := false
		for _, p := range res.Problems {
			if p.Where == "d2" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no problem at d2: %+v", name, res.Problems)
		}
		if got := st.feats[f.ID]; !reflect.DeepEqual(got.State, before.State) || got.Plan != nil || got.PlanRev != 0 {
			t.Errorf("%s: store changed: %+v", name, got)
		}
	}
}

func TestSavePlanQuestionsAndNoTests(t *testing.T) {
	q := validPlan()
	q.Questions = []domain.Question{{Question: "Which?", Header: "Pick", Options: []domain.Option{
		{Label: "A", Description: "a", Recommended: true}, {Label: "B", Description: "b"}}}}
	nt := validPlan()
	nt.NoTests = true
	for _, c := range []struct {
		p    domain.Plan
		want domain.Phase
	}{{q, domain.PhaseQuestions}, {nt, domain.PhaseNoTests}} {
		h, st := flowHooks(false)
		f := startedFeature(t, h, "go")
		if res, err := h.SavePlan(context.Background(), f.ID, planReader(t, c.p)); err != nil || len(res.Problems) != 0 {
			t.Fatalf("res = %+v err = %v", res, err)
		}
		if got := st.feats[f.ID].State.Phase; got != c.want {
			t.Errorf("phase = %s, want %s", got, c.want)
		}
	}
}

func TestSavePlanOutsidePlanningFails(t *testing.T) {
	h, _ := flowHooks(false)
	f := startedFeature(t, h, "go")
	if _, err := h.SavePlan(context.Background(), f.ID, planReader(t, validPlan())); err != nil {
		t.Fatal(err)
	}
	_, err := h.SavePlan(context.Background(), f.ID, planReader(t, validPlan()))
	if err == nil || !strings.Contains(err.Error(), "approval") {
		t.Errorf("err = %v", err)
	}
	if _, err := h.SavePlan(context.Background(), "nope", planReader(t, validPlan())); err == nil {
		t.Error("missing feature accepted")
	}
}

func TestPreToolPlannerGetsInjectedPrompt(t *testing.T) {
	h, _ := flowHooks(false)
	h.Exe = "C:/bin/nxy.exe"
	req := "add  a flag\n  verbatim"
	f := startedFeature(t, h, req)
	r := h.Handle(context.Background(), agentEv("PreToolUse", "nxy:planner"))
	if !strings.Contains(r.Prompt, req) || !strings.Contains(r.Prompt, "C:/bin/nxy.exe") || !strings.Contains(r.Prompt, f.ID) || r.Deny != "" {
		t.Errorf("response = %+v", r)
	}
}

func TestPreToolRolesOutOfOrder(t *testing.T) {
	h, _ := flowHooks(false)
	startedFeature(t, h, "go")
	r := h.Handle(context.Background(), agentEv("PreToolUse", "nxy:implementer"))
	if !strings.Contains(r.Deny, "plan not approved") || !strings.Contains(r.Deny, "Planificar") {
		t.Errorf("implementer: %+v", r)
	}
	r = h.Handle(context.Background(), agentEv("PreToolUse", "nxy:reviewer"))
	if !strings.Contains(r.Deny, "out of order") {
		t.Errorf("reviewer: %+v", r)
	}
	if r := h.Handle(context.Background(), agentEv("PreToolUse", "Explore")); r != (HookResponse{}) {
		t.Errorf("foreign agent: %+v", r)
	}
	sub := agentEv("PreToolUse", "nxy:implementer")
	sub.AgentID = "a1"
	if r := h.Handle(context.Background(), sub); r != (HookResponse{}) {
		t.Errorf("subagent call: %+v", r)
	}
	other := agentEv("PreToolUse", "nxy:implementer")
	other.ProjectDir, other.Cwd = "/q", "/q"
	if r := h.Handle(context.Background(), other); r != (HookResponse{}) {
		t.Errorf("no feature: %+v", r)
	}
}

func TestPostToolPlannerWithoutPlanRetriesOnce(t *testing.T) {
	h, st := flowHooks(false)
	f := startedFeature(t, h, "go")
	r := h.Handle(context.Background(), agentEv("PostToolUse", "nxy:planner"))
	if r.Next == nil || r.Next.Feature.Next.Kind != domain.DispatchPlanner || !r.Next.Feature.Next.Retry {
		t.Fatalf("first return: %+v", r)
	}
	if st.feats[f.ID].State.Phase != domain.PhasePlanning {
		t.Errorf("phase = %s", st.feats[f.ID].State.Phase)
	}
	r = h.Handle(context.Background(), agentEv("PostToolUse", "nxy:planner"))
	if r.Next == nil || r.Next.Feature.State.Phase != domain.PhasePlannerFailed || r.Next.Feature.Next.Kind != domain.AskDecision {
		t.Fatalf("second return: %+v", r)
	}
}

func TestPostToolPlannerAfterSaveRepeatsStep(t *testing.T) {
	h, st := flowHooks(false)
	f := startedFeature(t, h, "go")
	if _, err := h.SavePlan(context.Background(), f.ID, planReader(t, validPlan())); err != nil {
		t.Fatal(err)
	}
	r := h.Handle(context.Background(), agentEv("PostToolUse", "nxy:planner"))
	if r.Next == nil || r.Next.Feature.Next.Kind != domain.AskApproval || r.Next.Feature.Plan == nil {
		t.Errorf("response = %+v", r)
	}
	if st.feats[f.ID].State.Phase != domain.PhaseApproval {
		t.Errorf("phase = %s", st.feats[f.ID].State.Phase)
	}
}

func replanBatch(n int, title string) domain.Batch {
	return domain.Batch{
		N: n, Title: title, Covers: []string{"R1"},
		Change: []domain.Change{{At: "cmd/main.go:10", What: "change " + title}},
		Test:   domain.BatchTest{Kind: domain.BatchTestNew, Name: "Test" + title, Accept: "go test ./cmd/"},
		Risk:   domain.RiskLow,
	}
}

// replanFeature is planning again with batches 1, 2 and 3 stored where only batch 2 is done.
func replanFeature(t *testing.T, steps []domain.Step, batches ...domain.Batch) (Hooks, *memStore, domain.Feature) {
	t.Helper()
	h, st, f := extensionFeature(t)
	f.Plan.Batches = batches
	f.State = domain.State{Phase: domain.PhasePlanning, Batches: len(batches), Steps: steps}
	f.ChangeNotes = []string{"cambio"}
	f.ChangeNow = 1
	f.Affected, f.Review, f.Docs = nil, nil, nil
	st.feats[f.ID] = f
	return h, st, f
}

func TestSavePlanReplan(t *testing.T) {
	ctx := context.Background()
	steps := []domain.Step{{N: 1}, {N: 2, Status: domain.StepAccepted}, {N: 3}}
	stored := []domain.Batch{replanBatch(1, "one"), replanBatch(2, "two"), replanBatch(3, "three")}
	submit := func(f domain.Feature, rep []domain.Replaced, bs ...domain.Batch) domain.Plan {
		p := validPlan()
		p.Batches = bs
		p.Replaced = rep
		return p
	}

	// a pending batch missing without a reason is refused
	h, st, f := replanFeature(t, steps, stored...)
	res, err := h.SavePlan(ctx, f.ID, planReader(t, submit(f, nil, replanBatch(1, "one"), replanBatch(2, "two"), replanBatch(4, "four"))))
	if err != nil || len(res.Problems) == 0 {
		t.Fatalf("missing pending: res = %+v err = %v", res, err)
	}
	if st.feats[f.ID].State.Phase != domain.PhasePlanning {
		t.Fatalf("a refused plan moved the feature: %+v", st.feats[f.ID].State)
	}

	// replaced alone is enough; the done batch is found by N, not by position
	rep := []domain.Replaced{{N: 3, Why: "ya no hace falta"}}
	res, err = h.SavePlan(ctx, f.ID, planReader(t, submit(f, rep, replanBatch(1, "other"), replanBatch(2, "rewritten"))))
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("replaced alone: res = %+v err = %v", res, err)
	}
	g := st.feats[f.ID]
	if len(g.Plan.Batches) != 2 || g.Plan.Batches[0].Title != "one" || g.Plan.Batches[1].Title != "two" {
		t.Errorf("batches = %+v", g.Plan.Batches)
	}
	if len(g.Plan.Replaced) != 1 || g.Plan.Replaced[0].N != 3 || g.Plan.Replaced[0].Title != "three" {
		t.Errorf("replaced = %+v", g.Plan.Replaced)
	}
	if g.State.Phase != domain.PhaseApproval {
		t.Errorf("phase = %s", g.State.Phase)
	}

	// a new batch is numbered after the max and the plan is sorted by N
	h, st, f = replanFeature(t, steps, stored...)
	res, err = h.SavePlan(ctx, f.ID, planReader(t, submit(f, nil, replanBatch(1, "one"), replanBatch(2, "two"), replanBatch(3, "three"), replanBatch(4, "four"))))
	if err != nil || len(res.Problems) != 0 {
		t.Fatalf("new batch: res = %+v err = %v", res, err)
	}
	if bs := st.feats[f.ID].Plan.Batches; len(bs) != 4 || bs[3].N != 4 {
		t.Errorf("batches = %+v", bs)
	}

	// a new batch below the max is refused
	h, st, f = replanFeature(t, steps, replanBatch(1, "one"), replanBatch(2, "two"), replanBatch(4, "four"))
	st.feats[f.ID] = func() domain.Feature {
		x := st.feats[f.ID]
		x.State.Steps = []domain.Step{{N: 1}, {N: 2, Status: domain.StepAccepted}, {N: 4}}
		return x
	}()
	res, err = h.SavePlan(ctx, f.ID, planReader(t, submit(f, nil, replanBatch(1, "one"), replanBatch(2, "two"), replanBatch(3, "three"), replanBatch(4, "four"))))
	if err != nil || len(res.Problems) == 0 {
		t.Fatalf("new N below max: res = %+v err = %v", res, err)
	}

	// replaced must name a pending batch, with a reason, and not be reused
	h, _, f = replanFeature(t, steps, stored...)
	for name, r := range map[string][]domain.Replaced{
		"done":   {{N: 2, Why: "x"}, {N: 3, Why: "x"}},
		"no why": {{N: 3}},
		"absent": {{N: 3, Why: "x"}, {N: 9, Why: "x"}},
	} {
		res, err = h.SavePlan(ctx, f.ID, planReader(t, submit(f, r, replanBatch(1, "one"), replanBatch(2, "two"))))
		if err != nil || len(res.Problems) == 0 {
			t.Errorf("replaced %s: res = %+v err = %v", name, res, err)
		}
	}
	res, err = h.SavePlan(ctx, f.ID, planReader(t, submit(f, rep, replanBatch(1, "one"), replanBatch(2, "two"), replanBatch(3, "again"))))
	if err != nil || len(res.Problems) == 0 {
		t.Errorf("replaced N reused: res = %+v err = %v", res, err)
	}

	// without pending batches a new one is still required
	h, _, f = replanFeature(t, []domain.Step{{N: 1, Status: domain.StepAccepted}}, replanBatch(1, "one"))
	res, err = h.SavePlan(ctx, f.ID, planReader(t, submit(f, nil, replanBatch(1, "one"))))
	if err != nil || len(res.Problems) == 0 {
		t.Errorf("no pending, no new batch: res = %+v err = %v", res, err)
	}

	// replaced outside a replan is refused
	h, st = flowHooks(false)
	pf := startedFeature(t, h, "algo")
	res, err = h.SavePlan(ctx, pf.ID, planReader(t, submit(pf, rep, replanBatch(1, "one"))))
	if err != nil || len(res.Problems) == 0 {
		t.Errorf("replaced in a first plan: res = %+v err = %v", res, err)
	}
}

type fakeProbe struct {
	miss  []domain.Miss
	calls int
}

func (f *fakeProbe) Missing(_ context.Context, _, accept string) []domain.Miss {
	f.calls++
	if strings.Contains(accept, "docker compose") {
		return f.miss
	}
	return nil
}

func TestSavePlanMissingCommand(t *testing.T) {
	ctx := context.Background()
	p := validPlan()
	p.Batches[0].Test.Accept = "docker compose run --rm app go test ./..."

	h, st := flowHooks(false)
	h.Probe = &fakeProbe{miss: []domain.Miss{{Cmd: "docker compose", Alt: "docker-compose"}}}
	f := startedFeature(t, h, "go")
	before := st.feats[f.ID]
	res, err := h.SavePlan(ctx, f.ID, planReader(t, p))
	if err != nil || len(res.Problems) != 1 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	pr := res.Problems[0]
	if pr.Where != "batch 1 test.accept" || !strings.Contains(pr.Msg, "falta docker compose; hay docker-compose") {
		t.Errorf("problem = %+v", pr)
	}
	if got := st.feats[f.ID]; got.Plan != before.Plan || got.State.Phase != before.State.Phase {
		t.Errorf("saved despite the missing command: %+v", got)
	}

	h, st = flowHooks(false)
	h.Probe = &fakeProbe{}
	f = startedFeature(t, h, "go")
	res, err = h.SavePlan(ctx, f.ID, planReader(t, p))
	if err != nil || len(res.Problems) != 0 || st.feats[f.ID].Plan == nil {
		t.Fatalf("all present: res = %+v err = %v", res, err)
	}
}
