package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func grantAnswerEv(root, session, question, answer string) HookEvent {
	return HookEvent{Name: "PostToolUse", Tool: "AskUserQuestion", ProjectDir: root, Cwd: root, SessionID: session,
		Answers: map[string]string{question: answer}}
}

func grantShellEv(root, session, cmd string) HookEvent {
	return HookEvent{Name: "PreToolUse", Tool: "Bash", Command: cmd, HasCommand: true, ProjectDir: root, Cwd: root, SessionID: session}
}

func grantEditEv(root, session, file string) HookEvent {
	ev := writeEv(root, file, "")
	ev.SessionID = session
	return ev
}

func TestWriteGrantLastsUntilTheNextPrompt(t *testing.T) {
	ctx := context.Background()
	h, _, _, root := gateHooks(t)
	h.Config = fakeConfig{}
	code := filepath.Join(root, "a", "b.go")

	// the refusal carries the question, with its two options
	r := h.Handle(ctx, grantEditEv(root, "s1", code))
	if r.Deny == "" || r.Ask == nil || r.Ask.Question != WriteGrantQuestion || len(r.Ask.Options) != 2 ||
		r.Ask.Options[0].Label != WriteGrantSmall || r.Ask.Options[1].Label != WriteGrantFeature {
		t.Fatalf("edit refusal = %+v", r)
	}
	if !strings.Contains(r.Deny, "/nxy:gate once") || !strings.Contains(r.Deny, "`/nxy:feature`") {
		t.Errorf("refusal lost its exits: %q", r.Deny)
	}
	if s := h.Handle(ctx, grantShellEv(root, "s1", "echo x > a.go")); s.Deny == "" || s.Ask == nil || s.Ask.Question != WriteGrantQuestion {
		t.Fatalf("shell refusal = %+v", s)
	}
	// no session to keep the answer: no question
	if x := h.Handle(ctx, grantEditEv(root, "", code)); x.Deny == "" || x.Ask != nil {
		t.Errorf("without a session: %+v", x)
	}

	// the yes grants this session, as many edits as it takes, by Edit and by shell
	h.Handle(ctx, grantAnswerEv(root, "s1", WriteGrantQuestion, WriteGrantSmall))
	for i := 0; i < 3; i++ {
		if r := h.Handle(ctx, grantEditEv(root, "s1", code)); r.Deny != "" {
			t.Fatalf("edit %d after the yes: %q", i, r.Deny)
		}
	}
	if r := h.Handle(ctx, grantShellEv(root, "s1", "echo x > a.go && echo y > b.go")); r.Deny != "" {
		t.Errorf("shell after the yes: %q", r.Deny)
	}
	// another session is not covered
	if r := h.Handle(ctx, grantEditEv(root, "s2", code)); r.Deny == "" {
		t.Errorf("other session went through")
	}

	// a hand-back is not the user
	hb := HookEvent{Name: "UserPromptSubmit", Prompt: "done", PromptFromAgent: true, HandBackAgent: "agent-1",
		ProjectDir: root, Cwd: root, SessionID: "s1"}
	h.Handle(ctx, hb)
	if r := h.Handle(ctx, grantEditEv(root, "s1", code)); r.Deny != "" {
		t.Errorf("a hand-back took the permission away: %q", r.Deny)
	}

	// the next message of the user does
	h.Handle(ctx, HookEvent{Name: "UserPromptSubmit", Prompt: "ahora otra cosa", ProjectDir: root, Cwd: root, SessionID: "s1"})
	if r := h.Handle(ctx, grantEditEv(root, "s1", code)); r.Deny == "" || r.Ask == nil {
		t.Errorf("edit after the next message: %+v", r)
	}
	if r := h.Handle(ctx, grantShellEv(root, "s1", "echo x > a.go")); r.Deny == "" {
		t.Errorf("shell after the next message went through")
	}
}

func TestWriteGrantOnlyComesFromTheUsersAnswer(t *testing.T) {
	ctx := context.Background()
	h, _, _, root := gateHooks(t)
	h.Config = fakeConfig{}
	code := filepath.Join(root, "b.go")

	// answers filled in by the model are refused, with no feature too
	pre := HookEvent{Name: "PreToolUse", Tool: "AskUserQuestion", Questions: []string{WriteGrantQuestion}, InputHasAnswers: true,
		ProjectDir: root, Cwd: root, SessionID: "s1"}
	if r := h.Handle(ctx, pre); r.Deny == "" {
		t.Errorf("pre-filled answers accepted")
	}
	pre.InputHasAnswers = false
	if r := h.Handle(ctx, pre); r.Deny != "" {
		t.Errorf("the plain question was refused: %q", r.Deny)
	}

	// a feature or any other answer grants nothing
	r := h.Handle(ctx, grantAnswerEv(root, "s1", WriteGrantQuestion, WriteGrantFeature))
	if !strings.Contains(r.Context, "/nxy:feature") {
		t.Errorf("feature answer context = %q", r.Context)
	}
	h.Handle(ctx, grantAnswerEv(root, "s1", WriteGrantQuestion, "dale nomás, lo que quieras"))
	if r := h.Handle(ctx, grantEditEv(root, "s1", code)); r.Deny == "" {
		t.Errorf("an answer that is not the yes granted writes")
	}
}
