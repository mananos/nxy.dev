package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
)

func TestCockpitListsWorktreeFeatures(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "userdir"))
	t.Setenv("USERPROFILE", filepath.Join(root, "userdir"))
	t.Setenv("NXY_HOME", filepath.Join(root, "nxyhome"))
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	repo := filepath.Join(root, "app")
	vsGit(t, root, "init", "-q", repo)
	for _, kv := range [][]string{{"user.name", "t"}, {"user.email", "t@example.com"}, {"commit.gpgsign", "false"}} {
		vsGit(t, repo, "config", kv[0], kv[1])
	}
	vsWrite(t, filepath.Join(repo, "a.txt"), "a\n")
	vsGit(t, repo, "add", ".")
	vsGit(t, repo, "commit", "-q", "-m", "init")
	wt := filepath.Join(root, "app-wt")
	vsGit(t, repo, "worktree", "add", "-q", "-b", "feature/b", wt)

	ctx := context.Background()
	clk := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	st, err := sqlite.Open(ctx, filepath.Join(root, "nxy.db"), func() time.Time { return clk })
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	key := platform.RepoKey(repo)
	aID, err := st.CreateFeature(ctx, domain.Feature{
		Repo: key, ProjectDir: repo, Home: "ck-a", Holds: []string{"ck-a"}, Request: "uno",
		State: domain.State{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	bID, err := st.CreateFeature(ctx, domain.Feature{
		Repo: key, ProjectDir: repo, Home: "ck-a", Holds: []string{"repo:" + wt}, InWorktree: true, Request: "dos",
		Repos: []domain.FeatureRepo{{Name: "app", Key: key, Root: repo, Checkout: wt, Branch: "feature/b"}},
		State: domain.State{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, cwd := range []string{repo, wt} {
		v := newViewSource(st, func(string) string { return "" }, cwd, func() time.Time { return clk }, time.UTC)
		c, err := v.Cockpit(ctx)
		v.Close()
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, it := range c.Features {
			seen[it.ID] = true
			if it.ID == bID && it.Phase == "" {
				t.Errorf("from %s: B phase = %q", cwd, it.Phase)
			}
		}
		if !seen[aID] || !seen[bID] {
			t.Errorf("from %s: cockpit = %+v", cwd, c)
		}
	}
}
