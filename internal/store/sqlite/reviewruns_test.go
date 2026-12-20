package sqlite

import (
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/report"
)

func linkFeature(t *testing.T, s *Store, session, feature string) {
	t.Helper()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO session_features (session_id, feature_id, linked_at) VALUES (?,?,1)`, session, feature); err != nil {
		t.Fatal(err)
	}
}

func reviewReader(t *testing.T, path string) *Reader {
	t.Helper()
	r, ok, err := OpenReadOnly(ctx, path)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func TestReviewRunsSumsByEngineAndModel(t *testing.T) {
	path := dbPath(t)
	s := mustOpen(t, path)
	linkFeature(t, s, "S1", "F1")
	linkFeature(t, s, "S1", "F2")
	linkFeature(t, s, "S2", "F3")
	for _, r := range []domain.AgentRun{
		{FeatureID: "F1", AgentID: "a1", Role: "reviewer", Engine: domain.EngineClaudeP, Model: "m1", TokensIn: 100, TokensOut: 10, CostUSD: 0.5, Calls: 1, StartedAt: 10, EndedAt: 20},
		{FeatureID: "F1", AgentID: "a2", Role: "reviewer-quick", Engine: domain.EngineClaudeP, Model: "m1", TokensIn: 200, TokensOut: 20, CostUSD: 0.25, Calls: 1, StartedAt: 10, EndedAt: 20},
		{FeatureID: "F2", AgentID: "a3", Role: "reviewer", Engine: domain.EngineClaudeP, Model: "m2", TokensIn: 1, TokensOut: 1, CostUSD: 1, Calls: 1, StartedAt: 10, EndedAt: 20},
		// the cost is unknown: counts as a run and in Unknown, adds nothing to USD
		{FeatureID: "F1", AgentID: "a4", Role: "reviewer", Engine: domain.EngineClaudeP, Model: "m1", TokensIn: 5, TokensOut: 5, CostUSD: 99, CostUnknown: true, Calls: 1, StartedAt: 10, EndedAt: 20},
		// other roles and other sessions' features do not count
		{FeatureID: "F1", AgentID: "a5", Role: "implementer", Engine: domain.EngineClaudeP, Model: "m1", TokensIn: 1000, CostUSD: 50, Calls: 1, StartedAt: 10, EndedAt: 20},
		{FeatureID: "F3", AgentID: "a6", Role: "reviewer", Engine: domain.EngineClaudeP, Model: "m1", TokensIn: 1000, CostUSD: 50, Calls: 1, StartedAt: 10, EndedAt: 20},
	} {
		if err := s.RecordAgentRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	got, err := reviewReader(t, path).ReviewRuns(ctx, "S1", 0, 0)
	want := []report.ReviewRun{
		{Engine: "claude-p", Model: "m1", Runs: 3, TokensIn: 305, TokensOut: 35, USD: 0.75, Unknown: 1},
		{Engine: "claude-p", Model: "m2", Runs: 1, TokensIn: 1, TokensOut: 1, USD: 1},
	}
	if err != nil || len(got) != len(want) {
		t.Fatalf("rows = %+v %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestReviewRunsWindow(t *testing.T) {
	path := dbPath(t)
	s := mustOpen(t, path)
	linkFeature(t, s, "S1", "F1")
	for _, r := range []domain.AgentRun{
		{FeatureID: "F1", AgentID: "early", Role: "reviewer", Engine: domain.EngineAgent, Model: "m", Calls: 1, StartedAt: 10, EndedAt: 20},
		{FeatureID: "F1", AgentID: "mid", Role: "reviewer", Engine: domain.EngineAgent, Model: "m", Calls: 1, StartedAt: 100, EndedAt: 200},
		{FeatureID: "F1", AgentID: "late", Role: "reviewer", Engine: domain.EngineAgent, Model: "m", Calls: 1, StartedAt: 300, EndedAt: 400},
	} {
		if err := s.RecordAgentRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	r := reviewReader(t, path)
	runs := func(since, until int64) int {
		t.Helper()
		got, err := r.ReviewRuns(ctx, "S1", since, until)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range got {
			n += x.Runs
		}
		return n
	}
	for _, c := range []struct {
		name         string
		since, until int64
		want         int
	}{
		{"open", 0, 0, 3},
		{"since only", 150, 0, 2},
		{"since keeps a run that ends on it", 200, 0, 2},
		{"since after all", 401, 0, 0},
		{"until only", 0, 100, 2},
		{"until keeps a run that starts on it", 0, 300, 3},
		{"until before all", 0, 9, 0},
		{"both", 100, 250, 1},
		{"a run that overlaps the window counts", 150, 160, 1},
	} {
		if got := runs(c.since, c.until); got != c.want {
			t.Errorf("%s: since %d until %d = %d runs, want %d", c.name, c.since, c.until, got, c.want)
		}
	}
}

func TestReviewRunsDatabaseBeforeEngineColumns(t *testing.T) {
	path := dbPath(t)
	migs, _ := embeddedMigrations()
	s, err := openWith(ctx, path, time.Now, migs[:23])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO session_features (session_id, feature_id, linked_at) VALUES ('S1','F1',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO agent_runs (feature_id, agent_id, role, calls, started_at, ended_at) VALUES ('F1','a','reviewer',1,1,2)`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	got, err := reviewReader(t, path).ReviewRuns(ctx, "S1", 0, 0)
	if err != nil || len(got) != 0 {
		t.Fatalf("old db = %+v %v", got, err)
	}
}

func TestReviewRunsEmptyEngineIsAgent(t *testing.T) {
	path := dbPath(t)
	s := mustOpen(t, path)
	linkFeature(t, s, "S1", "F1")
	for _, r := range []domain.AgentRun{
		{FeatureID: "F1", AgentID: "a1", Role: "reviewer", Engine: domain.EngineAgent, Model: "m", TokensIn: 10, Calls: 1, StartedAt: 1, EndedAt: 2},
		{FeatureID: "F1", AgentID: "a2", Role: "reviewer", Model: "m", TokensIn: 20, Calls: 1, StartedAt: 1, EndedAt: 2},
	} {
		if err := s.RecordAgentRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	// a row with a truly empty engine, as a writer that left it blank would store it
	if _, err := s.db.ExecContext(ctx, `UPDATE agent_runs SET engine='' WHERE agent_id='a2'`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	got, err := reviewReader(t, path).ReviewRuns(ctx, "S1", 0, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("rows = %+v %v", got, err)
	}
	if want := (report.ReviewRun{Engine: "agent", Model: "m", Runs: 2, TokensIn: 30}); got[0] != want {
		t.Errorf("row = %+v, want %+v", got[0], want)
	}
}
