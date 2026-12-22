package app

import (
	"context"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/ask"
	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

// waitHooks builds the hooks with a feature waiting for its plan approval.
func waitHooks(t *testing.T) (Hooks, *memStore, domain.Feature) {
	t.Helper()
	h, st := flowHooks(false)
	f := approvalFeature(t, h, validPlan())
	return h, st, st.feats[f.ID]
}

// approvalAsk is the AskUserQuestion call of the approval question of f.
func approvalAsk(f domain.Feature) HookEvent {
	var qs []string
	if a, ok := ask.For(f); ok {
		for _, q := range a.Questions {
			qs = append(qs, q.Question)
		}
	}
	return HookEvent{Name: "PreToolUse", Tool: ToolAskUser, ProjectDir: "/p", Cwd: "/p", SessionID: "s1", ToolUseID: "tu1",
		Questions: qs}
}

func TestAskUserQuestionIsNeverHeld(t *testing.T) {
	h, _, f := waitHooks(t)
	ev := approvalAsk(f)
	if len(ev.Questions) != 1 || ev.Questions[0] != plan.ApprovalQuestion(f.ID, f.PlanRev) {
		t.Fatalf("questions = %+v", ev.Questions)
	}
	if r := h.Handle(context.Background(), ev); r.Deny != "" {
		t.Fatalf("response = %+v", r)
	}
	sub := ev
	sub.AgentID = "a1"
	if r := h.Handle(context.Background(), sub); r.Deny != "" {
		t.Errorf("subagent: %+v", r)
	}
}

func TestPrefilledAnswersToNxyQuestionsStillDenied(t *testing.T) {
	h, _, f := waitHooks(t)
	ev := approvalAsk(f)
	ev.InputHasAnswers = true
	if r := h.Handle(context.Background(), ev); r.Deny == "" {
		t.Fatalf("response = %+v", r)
	}
}

func postApproval(f domain.Feature, answer string) HookEvent {
	ev := approvalAsk(f)
	ev.Name = "PostToolUse"
	ev.Answers = map[string]string{ev.Questions[0]: answer}
	return ev
}

func TestTitleRestoredAfterAnsweringANxyQuestion(t *testing.T) {
	h, _, f := waitHooks(t)
	r := h.Handle(context.Background(), postApproval(f, plan.Approve))
	if r.Title != TitleRestore {
		t.Fatalf("title = %v, response = %+v", r.Title, r)
	}
}

func TestTitleNoneForAForeignQuestion(t *testing.T) {
	h, _, f := waitHooks(t)
	ev := postApproval(f, "Tabs")
	ev.Questions = []string{"Tabs or spaces?"}
	ev.Answers = map[string]string{"Tabs or spaces?": "Tabs"}
	if r := h.Handle(context.Background(), ev); r.Title != TitleNone {
		t.Fatalf("title = %v", r.Title)
	}
}

func TestTitlePendingWhenTheNextStepAsks(t *testing.T) {
	h, st, f := waitHooks(t)
	g := st.feats[f.ID]
	g.State.Phase = domain.PhasePlannerFailed
	g.Undelivered = true
	st.feats[f.ID] = g
	ev := HookEvent{Name: EventTurnEnd, ProjectDir: "/p", Cwd: "/p", SessionID: "s1"}
	r := h.Handle(context.Background(), ev)
	if r.Next == nil || r.Title != TitlePending {
		t.Fatalf("title = %v, response = %+v", r.Title, r)
	}
}

func TestTitlePendingBeatsRestore(t *testing.T) {
	h, st, f := waitHooks(t)
	// An answer nxy cannot read asks the same question again: the title stays pending.
	g := st.feats[f.ID]
	g.State.Phase = domain.PhasePlannerFailed
	st.feats[f.ID] = g
	ev := postApproval(f, "no es una opcion")
	ev.Questions = []string{plan.PlannerFailedQuestion(f.ID)}
	ev.Answers = map[string]string{plan.PlannerFailedQuestion(f.ID): "no es una opcion"}
	r := h.Handle(context.Background(), ev)
	if r.Next == nil || r.Title != TitlePending {
		t.Fatalf("title = %v, response = %+v", r.Title, r)
	}
}
