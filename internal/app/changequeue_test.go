package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
)

// queueFeature starts a feature in phase p with the given steps.
func queueFeature(t *testing.T, p domain.Phase, steps ...domain.Step) (Hooks, *memStore, string) {
	t.Helper()
	h, st, id := changeFeature(t, p)
	f := st.feats[id]
	f.State = domain.State{Phase: p, Batches: len(steps), Steps: steps}
	for _, s := range steps {
		if s.Status == domain.StepFailed {
			f.State.Batch = s.N
		}
	}
	st.feats[id] = f
	return h, st, id
}

// raceStore runs hook once before the first Transition, like another process moving the feature.
type raceStore struct {
	*memStore
	hook func()
}

func (r *raceStore) Transition(ctx context.Context, id string, fn func(domain.Feature) (domain.Feature, error)) error {
	if r.hook != nil {
		h := r.hook
		r.hook = nil
		h()
	}
	return r.memStore.Transition(ctx, id, fn)
}

func TestChangeQueue(t *testing.T) {
	ctx := context.Background()
	live := []domain.Step{{N: 1, Status: domain.StepVerifying, Launched: true}, {N: 2, After: []int{1}}}

	// queue with aviso and order
	h, st, id := queueFeature(t, domain.PhaseRunningBatch, live...)
	r := h.Handle(ctx, prompt("/nxy:change primero"))
	for _, want := range []string{"1", "primero", "lote", "/nxy:change"} {
		if !strings.Contains(r.Deny, want) {
			t.Fatalf("aviso %q lacks %q", r.Deny, want)
		}
	}
	r = h.Handle(ctx, prompt("/nxy:change segundo"))
	if !strings.Contains(r.Deny, "2") || !strings.Contains(r.Deny, "segundo") {
		t.Fatalf("second aviso = %q", r.Deny)
	}
	f := st.feats[id]
	if len(f.QueuedChanges) != 2 || strings.TrimSpace(f.QueuedChanges[0]) != "primero" || strings.TrimSpace(f.QueuedChanges[1]) != "segundo" {
		t.Fatalf("queue = %q", f.QueuedChanges)
	}
	if f.State.Phase != domain.PhaseRunningBatch || len(f.ChangeNotes) != 0 {
		t.Fatalf("queueing moved the feature: %+v", f)
	}

	// drain on the last green: one replan with the whole queue
	nf, as, err := h.advance(ctx, id, flow.Event{Kind: flow.Green, Batch: 1})
	if err != nil {
		t.Fatal(err)
	}
	if nf.State.Phase != domain.PhasePlanning || mainThreadAction(as).Kind != domain.DispatchPlanner {
		t.Fatalf("drain: %s %+v", nf.State.Phase, as)
	}
	g := st.feats[id]
	if len(g.QueuedChanges) != 0 || len(g.ChangeNotes) != 2 || g.ChangeNow != 2 {
		t.Fatalf("drain: queue=%q notes=%q now=%d", g.QueuedChanges, g.ChangeNotes, g.ChangeNow)
	}

	// planning after batches ran: queued for the next replan
	r = h.Handle(ctx, prompt("/nxy:change tercero"))
	if r.Deny == "" || len(st.feats[id].QueuedChanges) != 1 {
		t.Fatalf("planning: %+v queue=%q", r, st.feats[id].QueuedChanges)
	}

	// planner retry with a queue: the earlier requests stay in 'plan now' (H2)
	nf, as, err = h.advance(ctx, id, flow.Event{Kind: flow.PlannerReturned})
	if err != nil {
		t.Fatal(err)
	}
	if nf.State.Phase != domain.PhasePlanning || mainThreadAction(as).Kind != domain.DispatchPlanner {
		t.Fatalf("retry: %s %+v", nf.State.Phase, as)
	}
	g = st.feats[id]
	if len(g.QueuedChanges) != 0 || len(g.ChangeNotes) != 3 || g.ChangeNow != 3 {
		t.Fatalf("retry: queue=%q notes=%q now=%d", g.QueuedChanges, g.ChangeNotes, g.ChangeNow)
	}

	// race: the last batch ends between the read and the Transition: replans, nothing stranded
	h, mst, id := queueFeature(t, domain.PhaseRunningBatch, live...)
	rs := &raceStore{memStore: mst}
	h.Store = rs
	rs.hook = func() {
		f := mst.feats[id]
		f.State = domain.State{Phase: domain.PhaseAffected, Batches: 2, Steps: []domain.Step{
			{N: 1, Status: domain.StepAccepted}, {N: 2, Status: domain.StepAccepted}}}
		mst.feats[id] = f
	}
	r = h.Handle(ctx, prompt("/nxy:change tarde"))
	f = mst.feats[id]
	if r.Next == nil || f.State.Phase != domain.PhasePlanning || len(f.QueuedChanges) != 0 || len(f.ChangeNotes) != 1 {
		t.Fatalf("race: %+v %+v", r, f)
	}

	// race: the feature moved to affected before the command: as today
	h, mst, id = queueFeature(t, domain.PhaseAffected, domain.Step{N: 1, Status: domain.StepAccepted})
	if r = h.Handle(ctx, prompt("/nxy:change ya")); r.Next == nil || len(mst.feats[id].QueuedChanges) != 0 {
		t.Fatalf("affected: %+v", r)
	}

	// failed: replans now with the failure kept and the aviso
	h, mst, id = queueFeature(t, domain.PhaseBatchFailed,
		domain.Step{N: 1, Status: domain.StepGreen}, domain.Step{N: 2, After: []int{1}, Status: domain.StepFailed})
	r = h.Handle(ctx, prompt("/nxy:change otra cosa"))
	f = mst.feats[id]
	if r.Next == nil || f.State.Phase != domain.PhasePlanning || f.Next.Kind != domain.DispatchPlanner {
		t.Fatalf("failed: %+v %+v", r, f.State)
	}
	if len(f.ChangeNotes) != 1 || len(f.QueuedChanges) != 0 || f.ChangeNow != 1 || !strings.Contains(r.Notice, "replanificando con 1 cambio") {
		t.Fatalf("failed: notes=%q queue=%q now=%d notice=%q", f.ChangeNotes, f.QueuedChanges, f.ChangeNow, r.Notice)
	}

	// pause
	h, mst, id = queueFeature(t, domain.PhaseBatchPause,
		domain.Step{N: 1, Status: domain.StepGreen}, domain.Step{N: 2, After: []int{1}})
	r = h.Handle(ctx, prompt("/nxy:change pausa"))
	if f = mst.feats[id]; r.Next == nil || f.State.Phase != domain.PhasePlanning || len(f.ChangeNotes) != 1 {
		t.Fatalf("pause: %+v %+v", r, f)
	}
}
