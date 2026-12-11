package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

// fakeBranches answers List with info and records Switch and AddWorktree calls.
type fakeBranches struct {
	info     BranchInfo
	switchE  error
	wtErr    error
	switches []string
	added    []string
	removed  []string
}

func (b *fakeBranches) List(context.Context, string) BranchInfo { return b.info }
func (b *fakeBranches) Switch(_ context.Context, dir, branch, base string) (BranchChange, error) {
	b.switches = append(b.switches, dir+" "+branch+" "+base)
	if b.switchE != nil {
		return BranchChange{}, b.switchE
	}
	return BranchChange{Command: "git switch -c " + branch + " " + base, Branch: branch, Created: true}, nil
}
func (b *fakeBranches) AddWorktree(_ context.Context, repo, branch, base string) (BranchChange, error) {
	if b.wtErr != nil {
		return BranchChange{}, b.wtErr
	}
	p := repo + ".worktrees/" + strings.ReplaceAll(branch, "/", "_")
	b.added = append(b.added, p)
	return BranchChange{Path: p, Branch: branch, Created: true}, nil
}
func (b *fakeBranches) RemoveWorktree(_ context.Context, _, path string) error {
	b.removed = append(b.removed, path)
	return nil
}
func (b *fakeBranches) OpenCommand(p string) string { return "code " + p }
func (b *fakeBranches) MissingDeps(string) bool     { return false }

func branchHooks(t *testing.T) (Hooks, *memStore, *fakeBranches, domain.Feature) {
	t.Helper()
	h, st := flowHooks(false)
	fb := &fakeBranches{info: BranchInfo{Branches: []string{"main", "dev", "feature/old"}, Default: "main", Current: "main"}}
	h.Branches = fb
	h.Changes = fakeChanges{head: "sha1"}
	f := approvalFeature(t, h, validPlan())
	return h, st, fb, f
}

func branchAnswers(f domain.Feature, branch, base string) HookEvent {
	ev := askPost(f, plan.BranchQuestion(f.ID), branch)
	if base != "" {
		ev.Answers[plan.BaseQuestion(f.ID, f.BranchOffer.Repos[0].Name)] = base
	}
	return ev
}

func approveToBranch(t *testing.T, h Hooks, st *memStore, f domain.Feature) domain.Feature {
	t.Helper()
	h.Handle(context.Background(), askPost(f, plan.ApprovalQuestion(f.ID, 1), plan.Approve))
	g := st.feats[f.ID]
	if g.State.Phase != domain.PhaseBranch || g.Next.Kind != domain.AskBranch || g.BranchOffer == nil {
		t.Fatalf("after approve: %+v offer=%+v", g.State, g.BranchOffer)
	}
	return g
}

type fakePropose bool

func (p fakePropose) Propose(string) bool { return bool(p) }

func approveOnly(h Hooks, f domain.Feature) {
	h.Handle(context.Background(), askPost(f, plan.ApprovalQuestion(f.ID, 1), plan.Approve))
}

func TestBranchProposeUnsetAndOnAsk(t *testing.T) {
	for name, p := range map[string]BranchPropose{"nil": nil, "on": fakePropose(true)} {
		h, st, _, f := branchHooks(t)
		h.Propose = p
		g := approveToBranch(t, h, st, f)
		if !g.BranchOffer.CanStay {
			t.Errorf("%s: offer = %+v", name, g.BranchOffer)
		}
	}
}

func TestBranchProposeOffStaysOneRepo(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	h.Propose = fakePropose(false)
	approveOnly(h, f)
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseRunningBatch || got.BranchOffer != nil || len(fb.switches) != 0 || len(fb.added) != 0 {
		t.Fatalf("state = %+v offer = %+v", got.State, got.BranchOffer)
	}
	rs := got.RepoList()
	if rs[0].Branch != "main" || rs[0].Base != "sha1" || got.Base != "sha1" || got.InWorktree {
		t.Errorf("repos = %+v", rs)
	}
}

func TestBranchProposeOffStaysTwoRepos(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	h.Propose = fakePropose(false)
	stayTwoRepos(t, st, f.ID)
	approveOnly(h, st.feats[f.ID])
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseRunningBatch || len(fb.switches) != 0 || len(fb.added) != 0 || got.InWorktree {
		t.Fatalf("state = %+v", got.State)
	}
	for _, r := range got.Repos {
		if r.Branch != "main" || r.Base != "sha1" {
			t.Errorf("repo = %+v", r)
		}
	}
}

func TestBranchProposeOffAsksInWorktreeOrDetached(t *testing.T) {
	h, st, _, f := branchHooks(t)
	h.Propose = fakePropose(false)
	g := st.feats[f.ID]
	g.InWorktree = true
	st.feats[f.ID] = g
	if g = approveToBranch(t, h, st, g); g.BranchOffer.CanStay {
		t.Errorf("offered in a worktree: %+v", g.BranchOffer)
	}
	h2, st2, fb2, f2 := branchHooks(t)
	h2.Propose = fakePropose(false)
	fb2.info.Current = ""
	if g2 := approveToBranch(t, h2, st2, f2); g2.BranchOffer.CanStay {
		t.Errorf("offered with a detached HEAD: %+v", g2.BranchOffer)
	}
}

func TestApproveAsksBranch(t *testing.T) {
	h, st, _, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	o := g.BranchOffer
	if len(o.Suggest) < 2 || len(o.Repos) != 1 || o.Repos[0].Bases[0] != "main" {
		t.Errorf("offer = %+v", o)
	}
	qs := plan.BranchQuestions(g)
	if len(qs) != 1 || qs[0].Question != plan.BranchQuestion(f.ID) || len(qs[0].Options) < 2 {
		t.Errorf("questions = %+v", qs)
	}
}

func TestBranchAsksBaseAfterBranch(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), askPost(g, plan.BranchQuestion(f.ID), "feature/new"))
	got := st.feats[f.ID]
	qs := plan.BranchQuestions(got)
	if got.State.Phase != domain.PhaseBranch || len(fb.switches) != 0 || len(qs) != 1 ||
		qs[0].Question != plan.BaseQuestion(f.ID, got.BranchOffer.Repos[0].Name) || len(qs[0].Options) != 3 {
		t.Fatalf("state = %+v questions = %+v", got.State, qs)
	}
	if !isNxyQuestion(got, qs[0].Question) {
		t.Errorf("%q is not an nxy question", qs[0].Question)
	}
}

func TestBranchExistingSkipsBase(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), askPost(g, plan.BranchQuestion(f.ID), "feature/old"))
	if st.feats[f.ID].State.Phase != domain.PhaseRunningBatch || len(fb.switches) != 1 {
		t.Errorf("phase = %s switches = %q", st.feats[f.ID].State.Phase, fb.switches)
	}
}

func TestBranchAnswerSwitchesInTheSessionFolder(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	r := h.Handle(context.Background(), branchAnswers(g, "feature/mine", "dev"))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseRunningBatch || got.State.Batch != 1 || r.Next == nil || r.Next.Feature.Next.Kind != domain.DispatchImplementer {
		t.Fatalf("state = %+v response = %+v", got.State, r)
	}
	if len(fb.switches) != 1 || fb.switches[0] != "/p feature/mine dev" || len(fb.added) != 0 {
		t.Errorf("switches = %q added = %q", fb.switches, fb.added)
	}
	rs := got.RepoList()
	if len(rs) != 1 || rs[0].Branch != "feature/mine" || rs[0].Base != "sha1" || got.Base != "sha1" || got.BranchOffer != nil {
		t.Errorf("repos = %+v base = %q", rs, got.Base)
	}
	if got.UsesWorktrees() || len(got.Held()) != 1 || got.Held()[0] != "repo:/p" {
		t.Errorf("held = %v", got.Held())
	}
	if !strings.Contains(r.Next.Note, "feature/mine") || !strings.Contains(r.Next.Note, "dev") {
		t.Errorf("note = %q", r.Next.Note)
	}
}

func TestBranchAlreadyOnItDoesNotSwitch(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), branchAnswers(g, "main", "main"))
	if st.feats[f.ID].State.Phase != domain.PhaseRunningBatch || len(fb.switches) != 0 {
		t.Errorf("phase = %s switches = %q", st.feats[f.ID].State.Phase, fb.switches)
	}
}

func TestBranchPartialAnswerAsksOnlyTheRest(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), askPost(g, plan.BranchQuestion(f.ID), "feature/mine"))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseBranch || len(fb.switches) != 0 || got.BranchOffer.Branch != "feature/mine" {
		t.Fatalf("state = %+v offer = %+v", got.State, got.BranchOffer)
	}
	qs := plan.BranchQuestions(got)
	if len(qs) != 1 || qs[0].Question != plan.BaseQuestion(f.ID, got.BranchOffer.Repos[0].Name) {
		t.Errorf("questions = %+v", qs)
	}
	h.Handle(context.Background(), askPost(got, qs[0].Question, "main"))
	if st.feats[f.ID].State.Phase != domain.PhaseRunningBatch || len(fb.switches) != 1 {
		t.Errorf("phase = %s switches = %q", st.feats[f.ID].State.Phase, fb.switches)
	}
}

func TestBranchGitErrorAsksAgain(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	fb.switchE = errors.New("tenés cambios sin commitear que se perderían")
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), branchAnswers(g, "feature/mine", "main"))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseBranch || got.BranchOffer.Error == "" || got.BranchOffer.Branch != "" {
		t.Fatalf("state = %+v offer = %+v", got.State, got.BranchOffer)
	}
	if len(plan.BranchQuestions(got)) != 1 {
		t.Errorf("questions = %+v", plan.BranchQuestions(got))
	}
}

func TestBranchInWorktreeHoldsOnlyTheWorktree(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := st.feats[f.ID]
	g.InWorktree = true
	st.feats[f.ID] = g
	g = approveToBranch(t, h, st, g)
	h.Handle(context.Background(), branchAnswers(g, "feature/mine", "main"))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseRunningBatch || len(fb.added) != 1 || len(fb.switches) != 0 {
		t.Fatalf("state = %+v added = %q switches = %q", got.State, fb.added, fb.switches)
	}
	rs := got.RepoList()
	if rs[0].Checkout != fb.added[0] || rs[0].Branch != "feature/mine" {
		t.Errorf("repos = %+v", rs)
	}
	if h := got.Held(); len(h) != 1 || h[0] != "repo:"+fb.added[0] {
		t.Errorf("held = %v", h)
	}
}

func TestParallelFeatureAsksBranchForItsWorktree(t *testing.T) {
	h, st, ss := sessionHooks()
	fb := &fakeBranches{info: BranchInfo{Branches: []string{"main", "dev", "feature/a"}, Default: "main", Current: "feature/a"}}
	h.Branches = fb
	h.Changes = fakeChanges{head: "sha1"}
	ctx := context.Background()
	a := h.Handle(ctx, promptFrom("s1", "/p", "/nxy:feature one"))
	if a.Next == nil {
		t.Fatalf("A = %+v", a)
	}
	b := h.Handle(ctx, promptFrom("s2", "/p", "/nxy:feature two"))
	if b.Next == nil || b.Deny != "" {
		t.Fatalf("B = %+v", b)
	}
	id := routedLarge(t, h, b.Next.Feature).ID
	if !st.feats[id].InWorktree {
		t.Fatalf("B is not in a worktree: %+v", st.feats[id])
	}
	res, err := h.SavePlan(ctx, id, planReader(t, validPlan()))
	if err != nil || res.Blocked != "" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	g := st.feats[id]
	if g.State.Phase != domain.PhaseApproval || len(g.Holds) != 0 {
		t.Fatalf("phase = %s holds = %v", g.State.Phase, g.Holds)
	}
	ev := askPost(g, plan.ApprovalQuestion(id, 1), plan.Approve)
	ev.SessionID = "s2"
	h.Handle(ctx, ev)
	g = st.feats[id]
	if g.State.Phase != domain.PhaseBranch || g.BranchOffer == nil {
		t.Fatalf("after approve: %s offer=%+v", g.State.Phase, g.BranchOffer)
	}
	if hasString(g.BranchOffer.Suggest, "feature/a") {
		t.Errorf("suggests the busy branch: %v", g.BranchOffer.Suggest)
	}
	ev = branchAnswers(g, "feature/b", "main")
	ev.SessionID = "s2"
	h.Handle(ctx, ev)
	got := st.feats[id]
	if got.State.Phase != domain.PhaseRunningBatch || len(fb.added) != 1 || len(fb.switches) != 0 {
		t.Fatalf("state = %+v added = %q switches = %q", got.State, fb.added, fb.switches)
	}
	if ss.rows["s2"].FeatureID != id {
		t.Errorf("link = %q", ss.rows["s2"].FeatureID)
	}
}

func stayTwoRepos(t *testing.T, st *memStore, id string) {
	t.Helper()
	g := st.feats[id]
	g.Repos = []domain.FeatureRepo{{Name: "api", Key: "repo:/p/api", Root: "/p/api"}, {Name: "web", Key: "repo:/p/web", Root: "/p/web"}}
	st.feats[id] = g
}

func TestBranchStayIsTheLastOptionAndNotRecommended(t *testing.T) {
	h, st, _, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	if !g.BranchOffer.CanStay || hasString(g.BranchOffer.Suggest, "main") {
		t.Fatalf("offer = %+v", g.BranchOffer)
	}
	qs := plan.BranchQuestions(g)
	opts := qs[0].Options
	last := opts[len(opts)-1]
	if len(opts) < 2 || len(opts) > 4 || last.Label != plan.StayBranch || last.Recommended || !opts[0].Recommended || !strings.Contains(last.Description, "main") {
		t.Errorf("options = %+v", opts)
	}
}

func TestBranchStayOneRepo(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), askPost(g, plan.BranchQuestion(f.ID), plan.StayBranch))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseRunningBatch || len(fb.switches) != 0 || len(fb.added) != 0 {
		t.Fatalf("state = %+v switches = %q added = %q", got.State, fb.switches, fb.added)
	}
	rs := got.RepoList()
	if rs[0].Branch != "main" || rs[0].Base != "sha1" || got.InWorktree || got.BranchOffer != nil {
		t.Errorf("repos = %+v", rs)
	}
}

func TestBranchStayTwoRepos(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	stayTwoRepos(t, st, f.ID)
	g := approveToBranch(t, h, st, st.feats[f.ID])
	if !g.BranchOffer.CanStay {
		t.Fatalf("offer = %+v", g.BranchOffer)
	}
	holds := append([]string(nil), g.Holds...)
	h.Handle(context.Background(), askPost(g, plan.BranchQuestion(f.ID), plan.StayBranch))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseRunningBatch || len(fb.switches) != 0 || len(fb.added) != 0 {
		t.Fatalf("state = %+v switches = %q added = %q", got.State, fb.switches, fb.added)
	}
	if got.InWorktree || strings.Join(got.Holds, ",") != strings.Join(holds, ",") {
		t.Errorf("inworktree = %v holds = %v want %v", got.InWorktree, got.Holds, holds)
	}
	for _, r := range got.Repos {
		if r.Branch != "main" || r.Base != "sha1" || r.Checkout != "" && r.Checkout != r.Root {
			t.Errorf("repo = %+v", r)
		}
	}
}

func TestBranchStayNotOfferedInWorktreeNorDetached(t *testing.T) {
	h, st, _, f := branchHooks(t)
	g := st.feats[f.ID]
	g.InWorktree = true
	st.feats[f.ID] = g
	if g = approveToBranch(t, h, st, g); g.BranchOffer.CanStay {
		t.Errorf("offered in a worktree: %+v", g.BranchOffer)
	}
	for _, o := range plan.BranchQuestions(g)[0].Options {
		if o.Label == plan.StayBranch {
			t.Errorf("option in a worktree: %+v", o)
		}
	}
	h2, st2, fb2, f2 := branchHooks(t)
	fb2.info.Current = ""
	if g2 := approveToBranch(t, h2, st2, f2); g2.BranchOffer.CanStay {
		t.Errorf("offered with a detached HEAD: %+v", g2.BranchOffer)
	}
}

func TestBranchStayWrittenAnywayAsksAgain(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	fb.info.Current = ""
	g := approveToBranch(t, h, st, f)
	h.Handle(context.Background(), askPost(g, plan.BranchQuestion(f.ID), plan.StayBranch))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseBranch || got.BranchOffer.Error == "" || got.BranchOffer.Branch != "" || len(fb.switches) != 0 {
		t.Fatalf("state = %+v offer = %+v", got.State, got.BranchOffer)
	}
}

func TestBranchWorktreeFailureAsksAgain(t *testing.T) {
	h, st, fb, f := branchHooks(t)
	g := st.feats[f.ID]
	g.InWorktree = true
	st.feats[f.ID] = g
	fb.wtErr = errors.New("la carpeta ya existe")
	g = approveToBranch(t, h, st, g)
	h.Handle(context.Background(), branchAnswers(g, "feature/mine", "main"))
	got := st.feats[f.ID]
	if got.State.Phase != domain.PhaseBranch || !strings.Contains(got.BranchOffer.Error, "ya existe") {
		t.Errorf("state = %+v offer = %+v", got.State, got.BranchOffer)
	}
}
