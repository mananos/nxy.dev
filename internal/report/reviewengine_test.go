package report

import (
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/host/claudecode/transcript"
)

func reviewStats(runs []ReviewRun, asJSON bool) Output {
	s := transcript.Session{SessionID: "abcdef1234567890", Project: "p"}
	s.Usage.Calls = 1
	return Stats(StatsData{Session: s, JSON: asJSON, Loc: time.UTC, ReviewRuns: runs})
}

func TestStatsReviewByEngine(t *testing.T) {
	runs := []ReviewRun{
		{Engine: "claude-p", Model: "sonnet", Runs: 3, TokensIn: 1000, TokensOut: 200, USD: 0.5},
		{Engine: "claude-p", Model: "haiku", Runs: 2, TokensIn: 10, TokensOut: 5, Unknown: 2},
	}
	out := reviewStats(runs, false)
	if out.Code != 0 {
		t.Fatalf("code %d: %s", out.Code, out.Stderr)
	}
	i := strings.Index(out.Stdout, "REVIEW POR MOTOR")
	if i < 0 {
		t.Fatalf("no section:\n%s", out.Stdout)
	}
	sec := out.Stdout[i:]
	if !strings.Contains(sec, "claude-p") || !strings.Contains(sec, "sonnet") || !strings.Contains(sec, "haiku") {
		t.Errorf("engine and models should show:\n%s", sec)
	}
	if !strings.Contains(sec, "desconocido") {
		t.Errorf("a run with no usage must say desconocido, not zero:\n%s", sec)
	}
	if !strings.Contains(sec, "fuera del total de la sesión") {
		t.Errorf("must say claude-p is outside the session total:\n%s", sec)
	}

	js := reviewStats(runs, true)
	if !strings.Contains(js.Stdout, `"reviewByEngine"`) || !strings.Contains(js.Stdout, `"claude-p"`) {
		t.Errorf("json lacks the review runs:\n%s", js.Stdout)
	}
}

func TestStatsReviewByEngineAbsent(t *testing.T) {
	if out := reviewStats(nil, false); strings.Contains(out.Stdout, "REVIEW POR MOTOR") {
		t.Errorf("no claude-p runs, no section:\n%s", out.Stdout)
	}
	js := reviewStats(nil, true)
	if strings.Contains(js.Stdout, "reviewByEngine") {
		t.Errorf("json must not carry the key without runs:\n%s", js.Stdout)
	}
}
