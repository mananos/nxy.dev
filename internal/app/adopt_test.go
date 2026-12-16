package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/review"
)

// adoptDiffs is the working tree the tests change between messages.
type adoptDiffs struct{ files []review.FileDiff }

func (d *adoptDiffs) Diff(context.Context, string, string) ([]review.FileDiff, error) {
	return d.files, nil
}

func diffsOf(paths ...string) []review.FileDiff {
	var out []review.FileDiff
	for _, p := range paths {
		out = append(out, review.FileDiff{Path: p, Status: "M", Text: "diff --git a/" + p + " b/" + p + "\n"})
	}
	return out
}

func adoptHooks(t *testing.T, head string, paths ...string) (Hooks, *memStore, *adoptDiffs, *fakeSessions) {
	t.Helper()
	h, st := flowHooks(false)
	ss := newFakeSessions()
	d := &adoptDiffs{files: diffsOf(paths...)}
	h.Sessions = ss
	h.Diffs = d
	h.Shell = &cmdShell{exit: map[string]int{}}
	h.Changes = fakeChanges{head: head, changed: []string{"pkg/a.go"}, files: []string{"pkg/a.go", "pkg/a_test.go"}}
	h.Graph = fakeGraph{GraphResult{Status: GraphOK, Tests: []string{"pkg/a_test.go"}}}
	h.Trees = fakeTrees{markerTree{"go.mod": true}}
	return h, st, d, ss
}

func adoptPrompt(text string) HookEvent {
	return HookEvent{Name: "UserPromptSubmit", Prompt: text, ProjectDir: "/p", Cwd: "/p", SessionID: "s1"}
}

func adoptAnswer(question, answer string) HookEvent {
	return HookEvent{Name: "PostToolUse", Tool: "AskUserQuestion", ProjectDir: "/p", Cwd: "/p", SessionID: "s1",
		Answers: map[string]string{question: answer}}
}

func TestReviewRunAdoptsTheWorkingTree(t *testing.T) {
	ctx := context.Background()
	h, st, _, ss := adoptHooks(t, "abc", "pkg/a.go", "pkg/b.go")

	r := h.Handle(ctx, adoptPrompt("/nxy:review run buscaba arreglar el parser"))
	if r.Deny != "" || r.Ask == nil || !strings.HasPrefix(r.Ask.Question, AdoptQuestion) {
		t.Fatalf("question = %+v", r)
	}
	if !strings.Contains(r.Ask.Question, "pkg/a.go") || !strings.Contains(r.Ask.Question, "pkg/b.go") {
		t.Errorf("the question does not list the files: %q", r.Ask.Question)
	}
	if len(r.Ask.Options) != 2 || r.Ask.Options[0].Label != AdoptYes || r.Ask.Options[1].Label != AdoptNo {
		t.Errorf("options = %+v", r.Ask.Options)
	}
	// nothing exists before the yes
	if len(st.feats) != 0 {
		t.Fatalf("a feature exists before the yes: %+v", st.feats)
	}
	if ss.rows["s1"].Adopt == "" {
		t.Fatalf("the pending was not kept")
	}

	r = h.Handle(ctx, adoptAnswer(r.Ask.Question, AdoptYes))
	if r.Next == nil {
		t.Fatalf("after the yes: %+v", r)
	}
	if len(st.feats) != 1 {
		t.Fatalf("features = %d", len(st.feats))
	}
	f := r.Next.Feature
	f = st.feats[f.ID]
	if f.State.Phase != domain.PhaseAffected || !f.State.Quick || f.Route != domain.RouteSmall || f.Base != "abc" ||
		f.Plan == nil || f.Risk.Declared || f.Request != "buscaba arreglar el parser" || f.Next.Kind != domain.RunAffected {
		t.Fatalf("feature = %+v", f)
	}
	if ss.rows["s1"].FeatureID != f.ID || ss.rows["s1"].Adopt != "" {
		t.Errorf("session = %+v", ss.rows["s1"])
	}

	// the affected tests run and, on green, the review follows (full: no risk was declared)
	res, err := h.RunAffected(ctx, f.ID)
	if err != nil || res.Verdict != AffectedGreen {
		t.Fatalf("affected = %+v err = %v", res, err)
	}
	if got := st.feats[f.ID].State.Phase; got != domain.PhaseReviewing {
		t.Errorf("phase after the affected tests = %s", got)
	}
}

func TestReviewRunExplainsAndCreatesNothing(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		prompt string
		head   string
		paths  []string
		active bool
		want   string
	}{
		{"without text", "/nxy:review run", "abc", []string{"a.go"}, false, "uso"},
		{"blank text", "/nxy:review run   ", "abc", []string{"a.go"}, false, "uso"},
		{"without changes", "/nxy:review run algo", "abc", nil, false, "no hay cambios"},
		{"without a commit", "/nxy:review run algo", "", []string{"a.go"}, false, "commit"},
		{"other feature active", "/nxy:review run algo", "abc", []string{"a.go"}, true, "feature"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, st, _, ss := adoptHooks(t, c.head, c.paths...)
			if c.active {
				if _, err := st.CreateFeature(ctx, domain.Feature{Repo: "repo:/p", Home: "repo:/p", Holds: []string{"repo:/p"}, ProjectDir: "/p",
					State: domain.State{Phase: domain.PhaseRunningBatch}}); err != nil {
					t.Fatal(err)
				}
			}
			before := len(st.feats)
			r := h.Handle(ctx, adoptPrompt(c.prompt))
			if r.Deny == "" || r.Ask != nil || !strings.Contains(r.Deny, c.want) {
				t.Fatalf("response = %+v, want deny with %q", r, c.want)
			}
			if len(st.feats) != before || ss.rows["s1"].Adopt != "" {
				t.Errorf("something was created or kept: %d features, adopt %q", len(st.feats), ss.rows["s1"].Adopt)
			}
		})
	}
}

func TestAdoptCountsDeletedFilesAndCutsLongLists(t *testing.T) {
	ctx := context.Background()
	h, st, d, _ := adoptHooks(t, "abc")
	d.files = []review.FileDiff{{Path: "gone.go", Status: "D", Text: "diff --git a/gone.go b/gone.go\n"}}
	r := h.Handle(ctx, adoptPrompt("/nxy:review run saqué un archivo"))
	if r.Ask == nil || !strings.Contains(r.Ask.Question, "gone.go") {
		t.Fatalf("a deleted file alone must count: %+v", r)
	}
	if len(st.feats) != 0 {
		t.Fatalf("created before the yes")
	}

	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, fmt.Sprintf("pkg/f%02d.go", i))
	}
	d.files = diffsOf(many...)
	r = h.Handle(ctx, adoptPrompt("/nxy:review run muchos"))
	if r.Ask == nil || strings.Contains(r.Ask.Question, "pkg/f39.go") || !strings.Contains(r.Ask.Question, "y 20 más") {
		t.Errorf("a long list is cut with how many are left: %+v", r.Ask)
	}
}

func TestAdoptAsksAgainWhenTheFilesChanged(t *testing.T) {
	ctx := context.Background()
	h, st, d, _ := adoptHooks(t, "abc", "a.go")
	r := h.Handle(ctx, adoptPrompt("/nxy:review run algo"))
	first := r.Ask.Question

	d.files = diffsOf("a.go", "b.go")
	r = h.Handle(ctx, adoptAnswer(first, AdoptYes))
	if r.Ask == nil || !strings.Contains(r.Ask.Question, "b.go") || len(st.feats) != 0 {
		t.Fatalf("files changed: %+v, %d features", r, len(st.feats))
	}
	// the new list is the one that counts
	h.Handle(ctx, adoptAnswer(r.Ask.Question, AdoptYes))
	if len(st.feats) != 1 {
		t.Fatalf("features after the second yes = %d", len(st.feats))
	}
}

func TestAdoptStopsWhenNothingIsLeft(t *testing.T) {
	ctx := context.Background()
	h, st, d, ss := adoptHooks(t, "abc", "a.go")
	r := h.Handle(ctx, adoptPrompt("/nxy:review run algo"))
	d.files = nil
	r = h.Handle(ctx, adoptAnswer(r.Ask.Question, AdoptYes))
	if r.Ask != nil || r.Next != nil || r.Context == "" || len(st.feats) != 0 || ss.rows["s1"].Adopt != "" {
		t.Fatalf("response = %+v, features %d", r, len(st.feats))
	}
}

func TestAdoptNoCreatesNothing(t *testing.T) {
	ctx := context.Background()
	h, st, _, ss := adoptHooks(t, "abc", "a.go")
	r := h.Handle(ctx, adoptPrompt("/nxy:review run algo"))
	r = h.Handle(ctx, adoptAnswer(r.Ask.Question, AdoptNo))
	if r.Next != nil || len(st.feats) != 0 || ss.rows["s1"].Adopt != "" {
		t.Fatalf("response = %+v, features %d", r, len(st.feats))
	}
}

func TestAdoptNextMessageTakesTheQuestionBack(t *testing.T) {
	ctx := context.Background()
	h, st, _, _ := adoptHooks(t, "abc", "a.go")
	r := h.Handle(ctx, adoptPrompt("/nxy:review run algo"))
	q := r.Ask.Question
	h.Handle(ctx, adoptPrompt("mejor otra cosa"))
	h.Handle(ctx, adoptAnswer(q, AdoptYes))
	if len(st.feats) != 0 {
		t.Fatalf("a stale yes created a feature")
	}
}

func TestAdoptNeverTakesAFolderAnotherFeatureTook(t *testing.T) {
	ctx := context.Background()
	h, st, _, _ := adoptHooks(t, "abc", "a.go")
	r := h.Handle(ctx, adoptPrompt("/nxy:review run algo"))
	if _, err := st.CreateFeature(ctx, domain.Feature{Repo: "repo:/p", Home: "repo:/p", Holds: []string{"repo:/p"}, ProjectDir: "/p",
		State: domain.State{Phase: domain.PhaseRunningBatch}}); err != nil {
		t.Fatal(err)
	}
	r = h.Handle(ctx, adoptAnswer(r.Ask.Question, AdoptYes))
	if r.Next != nil || len(st.feats) != 1 || (r.Context == "" && r.Deny == "") {
		t.Fatalf("response = %+v, features %d", r, len(st.feats))
	}
	for _, f := range st.feats {
		if f.InWorktree {
			t.Errorf("a worktree was asked for: %+v", f)
		}
	}
}

func TestAdoptRefusesPrefilledAnswers(t *testing.T) {
	ctx := context.Background()
	h, st, _, _ := adoptHooks(t, "abc", "a.go")
	r := h.Handle(ctx, adoptPrompt("/nxy:review run algo"))
	pre := HookEvent{Name: "PreToolUse", Tool: "AskUserQuestion", Questions: []string{r.Ask.Question}, InputHasAnswers: true,
		ProjectDir: "/p", Cwd: "/p", SessionID: "s1"}
	if got := h.Handle(ctx, pre); got.Deny == "" {
		t.Errorf("pre-filled answers accepted")
	}
	pre.InputHasAnswers = false
	if got := h.Handle(ctx, pre); got.Deny != "" {
		t.Errorf("the plain question was refused: %q", got.Deny)
	}
	if len(st.feats) != 0 {
		t.Errorf("created a feature")
	}
}

func TestAdoptIgnoresWhatTheUserDidNotType(t *testing.T) {
	ctx := context.Background()
	h, st, _, ss := adoptHooks(t, "abc", "a.go")
	ev := adoptPrompt("/nxy:review run algo")
	ev.PromptFromAgent = true
	r := h.Handle(ctx, ev)
	if r.Ask != nil || len(st.feats) != 0 || ss.rows["s1"].Adopt != "" {
		t.Fatalf("an agent message adopted: %+v", r)
	}
}
