package flow

import (
	"reflect"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func replans(t *testing.T, what string, s st, as []domain.Action) {
	t.Helper()
	if s.Phase != domain.PhasePlanning || !reflect.DeepEqual(as, acs(domain.DispatchPlanner)) {
		t.Fatalf("%s: %s %+v", what, s.Phase, as)
	}
}

func TestQueuedChanges(t *testing.T) {
	// hold: with a queue a green batch does not start the pending one while another still runs.
	s := st{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 3, Steps: sps(
		domain.Step{N: 1, Status: domain.StepVerifying, Launched: true},
		domain.Step{N: 2, Status: domain.StepRunning, Launched: true},
		domain.Step{N: 3, After: []int{1}},
	)}
	g, as, err := Next(s, Event{Kind: Green, Batch: 1, Queued: 1})
	if err != nil || g.Phase != domain.PhaseRunningBatch || !reflect.DeepEqual(as, one(await(2))) {
		t.Fatalf("hold: %s %+v %v", g.Phase, as, err)
	}
	if st3 := findStep(g.Steps, 3); st3.Status != domain.StepPending {
		t.Fatalf("hold: batch 3 started: %+v", st3)
	}
	// without a queue it starts, as always
	g0, _, _ := Next(s, Event{Kind: Green, Batch: 1})
	if st3 := findStep(g0.Steps, 3); st3.Status != domain.StepRunning {
		t.Fatalf("no queue: batch 3 did not start: %+v", st3)
	}

	// the last live step ends: replan, not the next batch.
	g2, as, err := Next(g, Event{Kind: BatchReturned, Batch: 2})
	if err != nil {
		t.Fatal(err)
	}
	g2, as, err = Next(g2, Event{Kind: Green, Batch: 2, Queued: 1})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "last green", g2, as)
	if st3 := findStep(g2.Steps, 3); st3.Status != domain.StepPending {
		t.Fatalf("last green: batch 3 started: %+v", st3)
	}

	// all done: replan instead of the affected tests.
	d := st{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 1, Steps: sps(
		domain.Step{N: 1, Status: domain.StepVerifying, Launched: true},
	)}
	dn, as, err := Next(d, Event{Kind: Green, Batch: 1, Queued: 2})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "all done", dn, as)

	// a failed batch with a queue: replan, not the decision.
	f := st{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 2, Steps: sps(
		domain.Step{N: 1, Status: domain.StepVerifying, Launched: true, Attempt: 1},
		domain.Step{N: 2, Status: domain.StepFailed},
	)}
	fn, as, err := Next(f, Event{Kind: Red, Batch: 1, Queued: 1})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "failed", fn, as)

	// pause: a green with the pause on and a queue replans instead of asking.
	p := st{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 2, Steps: sps(
		domain.Step{N: 1, Status: domain.StepVerifying, Launched: true},
		domain.Step{N: 2, After: []int{1}},
	)}
	pn, as, err := Next(p, Event{Kind: Green, Batch: 1, Pause: true, Queued: 1})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "pause", pn, as)

	// branchReady with a queue replans before launching.
	b, as, err := Next(atBranch(), Event{Kind: BranchReady, Queued: 1})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "branch", b, as)

	// relaunch with a queue and nothing live also replans.
	r := st{Phase: domain.PhaseRunningBatch, Batch: 2, Batches: 2, Steps: sps(
		domain.Step{N: 1, Status: domain.StepGreen},
		domain.Step{N: 2, After: []int{1}},
	)}
	rn, as, err := Next(r, Event{Kind: Relaunch, Queued: 1})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "relaunch", rn, as)
}

func TestChangeInFailedAndPause(t *testing.T) {
	failed := st{Phase: domain.PhaseBatchFailed, Batch: 2, Batches: 2, Steps: sps(
		domain.Step{N: 1, Status: domain.StepGreen},
		domain.Step{N: 2, After: []int{1}, Status: domain.StepFailed},
	)}
	got, as, err := Next(failed, Event{Kind: ChangeRequested, HasNote: true})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "failed", got, as)
	if !reflect.DeepEqual(got.Steps, failed.Steps) {
		t.Fatalf("failed: steps changed: %+v", got.Steps)
	}
	if _, _, err := Next(failed, Event{Kind: ChangeRequested}); err == nil {
		t.Fatal("failed without note must be out of order")
	}

	pause := st{Phase: domain.PhaseBatchPause, Batch: 1, Batches: 2, Held: true, Steps: sps(
		domain.Step{N: 1, Status: domain.StepGreen},
		domain.Step{N: 2, After: []int{1}},
	)}
	got, as, err = Next(pause, Event{Kind: ChangeRequested, HasNote: true})
	if err != nil {
		t.Fatal(err)
	}
	replans(t, "pause", got, as)

	// running_batch stays out of order: the app queues it.
	run := st{Phase: domain.PhaseRunningBatch, Batch: 1, Batches: 2, Steps: sps(
		domain.Step{N: 1, Status: domain.StepRunning},
	)}
	if _, _, err := Next(run, Event{Kind: ChangeRequested, HasNote: true}); err == nil {
		t.Fatal("running_batch must stay out of order")
	}
}

func TestPlanSavedResetsHeld(t *testing.T) {
	s := st{Phase: domain.PhasePlanning, Batches: 2, Held: true, Steps: sps(
		domain.Step{N: 1, Status: domain.StepGreen},
	)}
	got, _, err := Next(s, Event{Kind: PlanSaved, Batches: 2, Steps: sps(spd(1, ""), spd(2, "", 1))})
	if err != nil {
		t.Fatal(err)
	}
	if got.Held {
		t.Fatal("plan saved must reset Held")
	}
}
