package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/host/claudecode/transcript"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
)

// One session with calls before and after the close of A, linked to A (done) and to B: each feature
// counts only its own calls of the main thread.
func TestFeatureMainThreadCutAndSeen(t *testing.T) { mainThreadCut(t, false) }

// Both links are made before reading: the closed feature keeps its session.
func TestClosedFeatureKeepsSessionAfterRelink(t *testing.T) { mainThreadCut(t, true) }

func mainThreadCut(t *testing.T, linkBoth bool) {
	root := t.TempDir()
	home := filepath.Join(root, "userdir")
	nxyHome := filepath.Join(root, "nxyhome")
	cwd := filepath.Join(root, "app")
	for _, d := range []string{home, nxyHome, filepath.Join(cwd, ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("NXY_HOME", nxyHome)
	t.Setenv("CLAUDE_PROJECT_DIR", cwd)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")

	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var lines []string
	for i, ts := range []string{"2026-11-11T10:10:00.000Z", "2026-11-11T10:20:00.000Z", "2026-11-11T12:10:00.000Z", "2026-11-11T12:20:00.000Z"} {
		lines = append(lines, fmt.Sprintf(`{"type":"assistant","uuid":"u%d","timestamp":"%s","requestId":"req%d","message":{"id":"msg%d","model":"claude-sonnet-4-6","usage":{"input_tokens":1000,"output_tokens":100,"cache_read_input_tokens":0,"cache_creation_input_tokens":0},"content":[{"type":"text","text":"x"}]}}`, i, ts, i, i))
	}
	dir := filepath.Join(home, ".claude", "projects", transcript.ProjectSlug(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sess-x.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	dbPath, err := platform.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	clk := at("2026-11-11T10:00:00Z")
	st, err := sqlite.Open(ctx, dbPath, func() time.Time { return clk })
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	key := platform.RepoKey(cwd)
	mk := func(created string) string {
		clk = at(created)
		id, err := st.CreateFeature(ctx, domain.Feature{Repo: key, ProjectDir: cwd, Home: "ck", Holds: []string{"ck"}, Request: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := mk("2026-11-11T10:00:00Z")
	clk = at("2026-11-11T11:00:00Z")
	if err := st.Transition(ctx, a, func(g domain.Feature) (domain.Feature, error) {
		g.State.Phase = domain.PhaseDone
		return g, nil
	}); err != nil {
		t.Fatal(err)
	}

	b := mk("2026-11-11T10:00:00Z")
	src := newViewSource(st, os.Getenv, cwd, func() time.Time { return at("2026-11-11T13:00:00Z") }, time.UTC)
	defer src.Close()
	rows, err := st.FeatureRows(ctx, sqlite.FeatureFilter{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if linkBoth {
		for _, id := range []string{a, b} {
			if err := st.LinkFeature(ctx, "sess-x", id); err != nil {
				t.Fatal(err)
			}
		}
	}
	calls := func(id string) int {
		t.Helper()
		if !linkBoth {
			if err := st.LinkFeature(ctx, "sess-x", id); err != nil {
				t.Fatal(err)
			}
		}
		for _, r := range rows {
			if r.Feature.ID != id {
				continue
			}
			fd, err := src.featureData(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			if fd.main == nil {
				return 0
			}
			return fd.main.Usage.Calls
		}
		t.Fatalf("no row for %s", id)
		return 0
	}
	if got := calls(a); got != 2 {
		t.Errorf("A (closed) counts %d main thread calls, want 2 (those before its close)", got)
	}
	if got := calls(b); got != 4 {
		t.Errorf("B counts %d main thread calls, want 4 (Seen is per feature)", got)
	}
}
