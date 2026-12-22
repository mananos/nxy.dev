package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// rootRepos puts every directory in one repo rooted at root.
type rootRepos struct{ root string }

func (r rootRepos) Key(dir string) string      { return "repo:" + r.root }
func (r rootRepos) Checkout(dir string) string { return "repo:" + r.root }
func (r rootRepos) Root(dir string) (string, bool) {
	if within(normPath(r.root, ""), normPath(dir, "")) {
		return r.root, true
	}
	return "", false
}

// countIgnored ignores build/ and *.log, and counts its calls and the paths it was given.
type countIgnored struct {
	calls int
	paths []string
	fail  bool
}

func (c *countIgnored) Ignored(_ context.Context, _ string, paths []string) map[string]bool {
	c.calls++
	c.paths = append(c.paths, paths...)
	out := map[string]bool{}
	if c.fail {
		return out
	}
	for _, p := range paths {
		if strings.HasPrefix(p, "build/") || strings.HasSuffix(p, ".log") || strings.HasPrefix(p, ".env") || strings.HasPrefix(p, ".git/") || strings.HasPrefix(p, ".claude/") {
			out[p] = true
		}
	}
	return out
}

func ignoredHooks(t *testing.T, state domain.State, next domain.Action) (Hooks, *countIgnored, string) {
	t.Helper()
	root := t.TempDir()
	h, st := flowHooks(false)
	h.Repos = rootRepos{root}
	h.Gate = newFakeGate()
	h.Config = fakeConfig{}
	ci := &countIgnored{}
	h.Ignored = ci
	seed(t, h, st, root, state, next)
	return h, ci, root
}

func TestShellWriteToGitOrNxyIsStopped(t *testing.T) {
	ctx := context.Background()
	bash := func(root, cmd string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Bash", Command: cmd, HasCommand: true, ProjectDir: root, Cwd: root}
	}
	stopped := []string{
		"echo x > .git/note",
		"echo x > .nxy/note",
		"echo x | tee .git/hooks/pre-commit",
		"cp a .nxy/b",
		"sed -i s/a/b/ .git/config",
		"cd .git && echo x > f",
		"echo x > build/a.js && echo y > .git/x",
		"echo y > .nxy/x && echo x > build/a.js",
	}
	t.Run("stopped", func(t *testing.T) {
		for _, c := range stopped {
			h, ci, root := ignoredHooks(t, runningState, runningNext)
			if r := h.Handle(ctx, bash(root, c)); r.Deny == "" {
				t.Errorf("%q passed", c)
			}
			if ci.calls != 0 {
				t.Errorf("%q: git asked %d times", c, ci.calls)
			}
		}
	})
	t.Run("powershell", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, runningState, runningNext)
		ev := HookEvent{Name: "PreToolUse", Tool: "PowerShell", Command: "Set-Content .git/note x", HasCommand: true, ProjectDir: root, Cwd: root}
		if r := h.Handle(ctx, ev); r.Deny == "" {
			t.Errorf("Set-Content .git/note passed")
		}
		if ci.calls != 0 {
			t.Errorf("git asked %d times", ci.calls)
		}
	})
	t.Run("failing git stops too", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, runningState, runningNext)
		ci.fail = true
		if r := h.Handle(ctx, bash(root, "echo x > .git/note")); r.Deny == "" {
			t.Errorf("passed with failing git")
		}
	})
	t.Run("git and nxy own commands pass", func(t *testing.T) {
		passes := []string{
			"git add -A",
			"git commit -m 'x > .git/x'",
			"git commit -F - <<'EOF'\nmsg\nEOF",
			"nxy status",
			"nxy note save <<'EOF'\ntext\nEOF",
			"git status 2>&1",
		}
		for _, c := range passes {
			h, ci, root := ignoredHooks(t, runningState, runningNext)
			if r := h.Handle(ctx, bash(root, c)); r.Deny != "" {
				t.Errorf("%q: deny = %q", c, r.Deny)
			}
			if ci.calls != 0 {
				t.Errorf("%q: git asked %d times", c, ci.calls)
			}
		}
	})
}

func TestIgnoredInsideClaudeWorktree(t *testing.T) {
	ctx := context.Background()
	newHooks := func(t *testing.T) (Hooks, *countIgnored, string) {
		t.Helper()
		root := filepath.Join(t.TempDir(), ".claude", "worktrees", "w")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		h, st := flowHooks(false)
		h.Repos = rootRepos{root}
		h.Gate = newFakeGate()
		h.Config = fakeConfig{}
		ci := &countIgnored{}
		h.Ignored = ci
		seed(t, h, st, root, runningState, runningNext)
		return h, ci, root
	}
	edit := func(root, file string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Write", FilePath: file, ProjectDir: root, Cwd: root}
	}
	bash := func(root, cmd string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Bash", Command: cmd, HasCommand: true, ProjectDir: root, Cwd: root}
	}

	t.Run("ignored files pass", func(t *testing.T) {
		h, ci, root := newHooks(t)
		if r := h.Handle(ctx, edit(root, filepath.Join(root, "build", "o.js"))); r.Deny != "" {
			t.Errorf("edit build/o.js: deny = %q", r.Deny)
		}
		if r := h.Handle(ctx, bash(root, "echo x > x.log")); r.Deny != "" {
			t.Errorf("shell x.log: deny = %q", r.Deny)
		}
		if r := h.Handle(ctx, bash(root, "echo x > build/o.js")); r.Deny != "" {
			t.Errorf("shell build/o.js: deny = %q", r.Deny)
		}
		if ci.calls == 0 {
			t.Fatalf("git never asked")
		}
		for _, p := range ci.paths {
			if p != "build/o.js" && p != "x.log" {
				t.Errorf("git got %q, want paths relative to the repo root", p)
			}
		}
	})

	t.Run("protected inside the repo stay stopped without git", func(t *testing.T) {
		h, ci, root := newHooks(t)
		for _, f := range []string{".git/config", ".nxy/x.db", ".claude/settings.json", ".env", "sub/.env.local"} {
			if r := h.Handle(ctx, edit(root, filepath.Join(root, filepath.FromSlash(f)))); r.Deny == "" {
				t.Errorf("edit %s passed", f)
			}
			if r := h.Handle(ctx, bash(root, "echo x > "+f)); r.Deny == "" {
				t.Errorf("shell %s passed", f)
			}
		}
		if r := h.Handle(ctx, edit(root, filepath.Join(root, "src", "a.go"))); r.Deny == "" {
			t.Errorf("versioned file passed")
		}
		for _, p := range ci.paths {
			if strings.HasPrefix(p, ".") || strings.Contains(p, ".env") {
				t.Errorf("git asked about protected %q", p)
			}
		}
	})
}

func TestIgnoredFilesWithActiveFeature(t *testing.T) {
	ctx := context.Background()
	edit := func(root, file, agent, typ string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Write", FilePath: file, AgentID: agent, AgentType: typ, AgentRole: testRole(typ), ProjectDir: root, Cwd: root}
	}
	bash := func(root, cmd string) HookEvent {
		return HookEvent{Name: "PreToolUse", Tool: "Bash", Command: cmd, HasCommand: true, ProjectDir: root, Cwd: root}
	}
	phases := []struct {
		name  string
		state domain.State
		next  domain.Action
	}{
		{"approval", approvalState, approvalNext},
		{"running", runningState, runningNext},
	}
	for _, p := range phases {
		t.Run(p.name+" edit and shell", func(t *testing.T) {
			h, ci, root := ignoredHooks(t, p.state, p.next)
			for _, f := range []string{"build/out.js", "debug.log", "sub/x.log"} {
				if r := h.Handle(ctx, edit(root, filepath.Join(root, filepath.FromSlash(f)), "", "")); r.Deny != "" {
					t.Errorf("edit %s: deny = %q", f, r.Deny)
				}
			}
			if r := h.Handle(ctx, edit(root, filepath.Join(root, "src", "a.go"), "", "")); !strings.Contains(r.Deny, "do not write code") {
				t.Errorf("versioned edit: deny = %q", r.Deny)
			}
			if r := h.Handle(ctx, bash(root, "echo x > build/out.js")); r.Deny != "" {
				t.Errorf("shell ignored: deny = %q", r.Deny)
			}
			if r := h.Handle(ctx, bash(root, "echo x > build/out.js && echo y > src/a.go")); r.Deny == "" {
				t.Errorf("mixed command passed")
			}
			if ci.calls == 0 {
				t.Errorf("git never asked")
			}
		})
	}

	t.Run("protected paths stay stopped without asking git", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, runningState, runningNext)
		for _, f := range []string{".git/config", ".nxy/x.db", ".claude/settings.json", ".env", ".env.local", "sub/.ENV", "sub/.Env.prod", "a/.GIT/x", "a/.Claude/x"} {
			if r := h.Handle(ctx, edit(root, filepath.Join(root, filepath.FromSlash(f)), "", "")); r.Deny == "" {
				t.Errorf("edit %s passed", f)
			}
		}
		if r := h.Handle(ctx, bash(root, "echo x > .env")); r.Deny == "" {
			t.Errorf("shell .env passed")
		}
		if r := h.Handle(ctx, bash(root, "echo x > build/a.js && echo y > .claude/s.json")); r.Deny == "" {
			t.Errorf("mixed with protected passed")
		}
		if ci.calls != 0 {
			t.Errorf("git asked %d times for protected paths: %v", ci.calls, ci.paths)
		}
	})

	t.Run("failing git stops", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, runningState, runningNext)
		ci.fail = true
		if r := h.Handle(ctx, edit(root, filepath.Join(root, "build", "o.js"), "", "")); r.Deny == "" {
			t.Errorf("edit passed with failing git")
		}
		if r := h.Handle(ctx, bash(root, "echo x > build/o.js")); r.Deny == "" {
			t.Errorf("shell passed with failing git")
		}
	})

	t.Run("no port stops as before", func(t *testing.T) {
		h, _, root := ignoredHooks(t, runningState, runningNext)
		h.Ignored = nil
		if r := h.Handle(ctx, edit(root, filepath.Join(root, "build", "o.js"), "", "")); r.Deny == "" {
			t.Errorf("edit passed without port")
		}
	})

	t.Run("one question per repo", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, runningState, runningNext)
		h.Handle(ctx, bash(root, "echo x > build/a.js && echo y > build/b.js && echo z > build/sub/c.js"))
		if ci.calls != 1 {
			t.Errorf("calls = %d, want 1", ci.calls)
		}
	})

	t.Run("original case reaches git", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, runningState, runningNext)
		h.Handle(ctx, edit(root, filepath.Join(root, "build", "MixedCase.js"), "", ""))
		if len(ci.paths) != 1 || ci.paths[0] != "build/MixedCase.js" {
			t.Errorf("paths = %v", ci.paths)
		}
	})

	t.Run("no git for what passes or is not the main thread", func(t *testing.T) {
		h, ci, root := ignoredHooks(t, domain.State{Phase: domain.PhaseQuick}, domain.Action{})
		h.Handle(ctx, edit(root, filepath.Join(root, "src", "a.go"), "", ""))
		h.Handle(ctx, bash(root, "echo x > src/a.go"))
		if ci.calls != 0 {
			t.Errorf("quick: %d calls", ci.calls)
		}

		h, ci, root = ignoredHooks(t, runningState, runningNext)
		outside := t.TempDir()
		h.Handle(ctx, edit(root, filepath.Join(outside, "x.go"), "", ""))
		h.Handle(ctx, bash(root, "echo x > "+filepath.ToSlash(filepath.Join(outside, "f"))))
		h.Handle(ctx, edit(root, filepath.Join(root, "build", "a.js"), "a1", "other:agent"))
		h.Handle(ctx, edit(root, filepath.Join(root, "build", "a.js"), "a2", roleDocumenter))
		h.Handle(ctx, bash(root, "echo x > build/a.js"))
		h.Handle(ctx, bash(root, "ls"))
		if ci.calls != 1 {
			t.Errorf("calls = %d, want only the main thread shell write", ci.calls)
		}

		h, ci, root = ignoredHooks(t, domain.State{Phase: domain.PhaseDone, Outcome: domain.OutcomeStopped}, domain.Action{})
		h.Handle(ctx, edit(root, filepath.Join(root, "build", "a.js"), "", ""))
		if ci.calls != 0 {
			t.Errorf("no feature: %d calls", ci.calls)
		}
	})
}
