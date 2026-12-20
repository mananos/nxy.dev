package sqlite

import (
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestAgentRuns(t *testing.T) {
	s := mustOpen(t, dbPath(t))
	a := domain.AgentRun{FeatureID: "F1", AgentID: "a2", Role: "implementer", Batch: 2, Calls: 3, TokensIn: 10, CostUSD: 0.5, StartedAt: 200, EndedAt: 300}
	b := domain.AgentRun{FeatureID: "F1", AgentID: "a1", Role: "scout", StartedAt: 100, EndedAt: 150, CostEstimated: true}
	for _, r := range []domain.AgentRun{a, b, {FeatureID: "F2", AgentID: "a1", StartedAt: 1}} {
		if err := s.RecordAgentRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.AgentRuns(ctx, "F1")
	if err != nil || len(got) != 2 || got[0] != b || got[1] != a {
		t.Fatalf("runs = %+v %v", got, err)
	}
	a.Calls, a.TokensIn, a.EndedAt = 5, 99, 400
	if err := s.RecordAgentRun(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, _ = s.AgentRuns(ctx, "F1")
	if len(got) != 2 || got[1] != a {
		t.Fatalf("after update = %+v", got)
	}
	if o, _ := s.AgentRuns(ctx, "F2"); len(o) != 1 {
		t.Fatalf("F2 = %+v", o)
	}
}

func TestAgentRunsSince(t *testing.T) {
	s := mustOpen(t, dbPath(t))
	for _, r := range []domain.AgentRun{
		{FeatureID: "F1", AgentID: "old", StartedAt: 10, EndedAt: 50},
		{FeatureID: "F1", AgentID: "edge", StartedAt: 60, EndedAt: 100},
		{FeatureID: "F2", AgentID: "new", StartedAt: 70, EndedAt: 200},
	} {
		if err := s.RecordAgentRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.AgentRunsSince(ctx, 100)
	if err != nil || len(got) != 2 || got[0].AgentID != "edge" || got[1].AgentID != "new" {
		t.Fatalf("since 100 = %+v %v", got, err)
	}
	if got, _ := s.AgentRunsSince(ctx, 201); len(got) != 0 {
		t.Fatalf("since 201 = %+v", got)
	}
}

func TestAgentRunRepeatedStopKeepsData(t *testing.T) {
	s := mustOpen(t, dbPath(t))
	a := domain.AgentRun{FeatureID: "F1", AgentID: "a1", Role: "implementer", Batch: 2, Model: "m", Calls: 3, TokensIn: 10, CostUSD: 0.5, StartedAt: 100, EndedAt: 200}
	if err := s.RecordAgentRun(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAgentRun(ctx, domain.AgentRun{FeatureID: "F1", AgentID: "a1", Role: "reviewer", EndedAt: 999}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.AgentRuns(ctx, "F1")
	if len(got) != 1 || got[0] != a {
		t.Fatalf("after empty repeat = %+v", got)
	}
}

func TestSweepDropsOldAgentRuns(t *testing.T) {
	s := mustOpen(t, dbPath(t))
	now := time.Now()
	old := now.Add(-agentRunTTL - time.Hour).UnixMilli()
	fresh := now.Add(-time.Hour).UnixMilli()
	s.RecordAgentRun(ctx, domain.AgentRun{FeatureID: "F1", AgentID: "old", StartedAt: old - 5, EndedAt: old})
	s.RecordAgentRun(ctx, domain.AgentRun{FeatureID: "F1", AgentID: "new", StartedAt: fresh - 5, EndedAt: fresh})
	if _, err := s.SweepNotes(ctx, now); err != nil {
		t.Fatal(err)
	}
	got, _ := s.AgentRuns(ctx, "F1")
	if len(got) != 1 || got[0].AgentID != "new" {
		t.Fatalf("after sweep = %+v", got)
	}
}

func TestMigrate11To12AddsAgentRuns(t *testing.T) {
	path := dbPath(t)
	migs, _ := embeddedMigrations()
	s, err := openWith(ctx, path, time.Now, migs[:11])
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2 := mustOpen(t, path)
	if err := s2.RecordAgentRun(ctx, domain.AgentRun{FeatureID: "F1", AgentID: "a"}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentRunEngine(t *testing.T) {
	s := mustOpen(t, dbPath(t))
	a := domain.AgentRun{FeatureID: "F1", AgentID: "a1", Role: "reviewer", Engine: domain.EngineClaudeP, Calls: 1, CostUnknown: true, StartedAt: 1, EndedAt: 2}
	if err := s.RecordAgentRun(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAgentRun(ctx, domain.AgentRun{FeatureID: "F1", AgentID: "a1", EndedAt: 9}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentRuns(ctx, "F1")
	if err != nil || len(got) != 1 || got[0] != a {
		t.Fatalf("round trip = %+v %v", got, err)
	}
}

func TestMigrate23To24OldRunsAreAgent(t *testing.T) {
	path := dbPath(t)
	migs, _ := embeddedMigrations()
	s, err := openWith(ctx, path, time.Now, migs[:23])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO agent_runs (feature_id, agent_id, role, calls, started_at, ended_at) VALUES ('F1','old','scout',2,1,2)`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2 := mustOpen(t, path)
	got, err := s2.AgentRuns(ctx, "F1")
	if err != nil || len(got) != 1 || got[0].Engine != domain.EngineAgent || got[0].CostUnknown {
		t.Fatalf("after migration = %+v %v", got, err)
	}
}

func TestMigrate17To18DropsEmptyAgentRuns(t *testing.T) {
	path := dbPath(t)
	migs, _ := embeddedMigrations()
	s, err := openWith(ctx, path, time.Now, migs[:17])
	if err != nil {
		t.Fatal(err)
	}
	empty := domain.AgentRun{FeatureID: "F1", AgentID: "empty", StartedAt: 1, EndedAt: 2}
	full := domain.AgentRun{FeatureID: "F1", AgentID: "full", Role: "scout", Calls: 2, StartedAt: 1, EndedAt: 2}
	noCalls := domain.AgentRun{FeatureID: "F1", AgentID: "nocalls", Role: "scout", StartedAt: 1, EndedAt: 2}
	for _, r := range []domain.AgentRun{empty, full, noCalls} {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO agent_runs (feature_id, agent_id, role, calls, started_at, ended_at) VALUES (?,?,?,?,?,?)`,
			r.FeatureID, r.AgentID, r.Role, r.Calls, r.StartedAt, r.EndedAt); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s2 := mustOpen(t, path)
	got, err := s2.AgentRuns(ctx, "F1")
	if err != nil || len(got) != 2 {
		t.Fatalf("after migration = %+v %v", got, err)
	}
	for _, r := range got {
		if r.AgentID == "empty" {
			t.Fatalf("empty run kept: %+v", got)
		}
	}
}
