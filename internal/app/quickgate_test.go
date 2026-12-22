package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestQuickPathGate(t *testing.T) {
	ctx := context.Background()
	mk := func(phase domain.Phase) (Hooks, string) {
		root := t.TempDir()
		h, st := flowHooks(false)
		h.Config = fakeConfig{}
		h.Exe = "/opt/nxy/nxy"
		if _, err := st.CreateFeature(ctx, domain.Feature{
			Repo: h.Repos.Key(root), ProjectDir: root, Request: "r", PlanRev: 1,
			State: domain.State{Phase: phase, Quick: phase == domain.PhaseQuick},
		}); err != nil {
			t.Fatal(err)
		}
		return h, root
	}
	edit := func(root, file, agent string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Edit", FilePath: file, AgentType: agent, AgentRole: testRole(agent), ProjectDir: root, Cwd: root}
	}
	sh := func(root, cmd string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Bash", Command: cmd, HasCommand: true, ProjectDir: root, Cwd: root}
	}

	h, root := mk(domain.PhaseQuick)
	if r := h.Handle(ctx, edit(root, filepath.Join(root, "x.go"), "")); r.Deny != "" {
		t.Errorf("quick edit denied: %+v", r)
	}
	if r := h.Handle(ctx, sh(root, "echo x > x.go")); r.Deny != "" {
		t.Errorf("quick shell write denied: %+v", r)
	}
	if r := h.Handle(ctx, edit(root, filepath.Join(t.TempDir(), "x.go"), "")); r.Deny != "" {
		t.Errorf("outside the repo denied: %+v", r)
	}
	foreign := edit(root, filepath.Join(root, "x.go"), "other:agent")
	foreign.AgentID = "a1"
	if r := h.Handle(ctx, foreign); r.Deny == "" {
		t.Errorf("foreign agent allowed in quick: %+v", r)
	}
	foreignSh := sh(root, "echo x > x.go")
	foreignSh.AgentID, foreignSh.AgentType = "a1", "other:agent"
	if r := h.Handle(ctx, foreignSh); r.Deny == "" {
		t.Errorf("foreign agent shell write allowed in quick: %+v", r)
	}

	for _, p := range []domain.Phase{domain.PhaseApproval, domain.PhasePlanning, domain.PhaseRouting} {
		h, root := mk(p)
		if r := h.Handle(ctx, edit(root, filepath.Join(root, "x.go"), "")); r.Deny == "" {
			t.Errorf("%s edit allowed", p)
		}
		if r := h.Handle(ctx, sh(root, "echo x > x.go")); r.Deny == "" {
			t.Errorf("%s shell write allowed", p)
		}
	}
}
