package app

import (
	"context"
	"strings"
	"testing"
)

func typed(root, text string) HookEvent {
	return HookEvent{Name: "UserPromptSubmit", Prompt: text, ProjectDir: root, Cwd: root, SessionID: "s1"}
}

func shellEv(root, tool, cmd string) HookEvent {
	return HookEvent{Name: "PreToolUse", Tool: tool, Command: cmd, HasCommand: true, ProjectDir: root, Cwd: root, SessionID: "s1"}
}

func TestModelCannotOpenTheGateItself(t *testing.T) {
	ctx := context.Background()
	h, _, _, root := gateHooks(t)

	opens := []string{
		`nxy gate once`,
		`nxy gate once search`,
		`"C:/Users/u/.nxy/bin/2.8.0/nxy.exe" gate once`,
		`sh "/p/bin/nxy.cmd" gate reads off`,
		`sh "/p/bin/nxy.cmd" gate reads off --repo`,
		`echo hi; nxy gate once`,
		`cd x && nxy gate reads off`,
		`'nxy' gate once`,
	}
	passes := []string{
		`nxy gate`,
		`nxy gate status`,
		`nxy gate reads on`,
		`echo gate once`,
		`go test ./...`,
	}

	h.Handle(ctx, typed(root, "hola, seguí"))
	for _, c := range opens {
		r := h.Handle(ctx, shellEv(root, "Bash", c))
		if r.Deny == "" || !strings.Contains(r.Deny, "/nxy:gate") {
			t.Errorf("after a plain message %q was not stopped: %q", c, r.Deny)
		}
	}
	if r := h.Handle(ctx, shellEv(root, "PowerShell", `& "C:\x\nxy.exe" gate once`)); r.Deny == "" {
		t.Errorf("PowerShell form not stopped")
	}
	for _, c := range passes {
		if r := h.Handle(ctx, shellEv(root, "Bash", c)); r.Deny != "" {
			t.Errorf("%q stopped: %q", c, r.Deny)
		}
	}
	sub := shellEv(root, "Bash", "nxy gate once")
	sub.AgentID = "a1"
	if r := h.Handle(ctx, sub); r.Deny == "" {
		t.Errorf("subagent not stopped")
	}
	skill := HookEvent{Name: "PreToolUse", Tool: "Skill", Skill: "nxy:gate", SkillArgs: "reads off", SessionID: "s1", ProjectDir: root}
	if r := h.Handle(ctx, skill); r.Deny == "" {
		t.Errorf("Skill nxy:gate reads off not stopped")
	}
	skill.SkillArgs = "status"
	if r := h.Handle(ctx, skill); r.Deny != "" {
		t.Errorf("Skill nxy:gate status stopped: %q", r.Deny)
	}
	skill.SkillArgs = "once"
	if r := h.Handle(ctx, skill); r.Deny == "" {
		t.Errorf("Skill nxy:gate once not stopped")
	}

	// the user typed the command
	h.Handle(ctx, typed(root, "/nxy:gate once"))
	for _, c := range opens {
		if r := h.Handle(ctx, shellEv(root, "Bash", c)); r.Deny != "" {
			t.Errorf("after /nxy:gate %q stopped: %q", c, r.Deny)
		}
	}
	if r := h.Handle(ctx, sub); r.Deny != "" {
		t.Errorf("subagent after /nxy:gate stopped: %q", r.Deny)
	}
	if r := h.Handle(ctx, skill); r.Deny != "" {
		t.Errorf("Skill after /nxy:gate stopped: %q", r.Deny)
	}

	// a hand-back or notification is not the user: it changes nothing
	ab := typed(root, "hola")
	ab.PromptFromAgent = true
	h.Handle(ctx, ab)
	if r := h.Handle(ctx, shellEv(root, "Bash", "nxy gate once")); r.Deny != "" {
		t.Errorf("agent prompt closed the gate: %q", r.Deny)
	}

	// the next typed message closes it again
	h.Handle(ctx, typed(root, "gracias"))
	if r := h.Handle(ctx, shellEv(root, "Bash", "nxy gate once")); r.Deny == "" {
		t.Errorf("gate stayed open after another message")
	}

	// unknown session counts as no
	ev := shellEv(root, "Bash", "nxy gate reads off")
	ev.SessionID = ""
	if r := h.Handle(ctx, ev); r.Deny == "" {
		t.Errorf("unknown session passed")
	}
}
