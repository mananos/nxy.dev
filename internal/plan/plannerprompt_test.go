package plan

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func queueFeature() domain.Feature {
	b := func(n int, title string) domain.Batch { return domain.Batch{N: n, Title: title} }
	return domain.Feature{
		ID:      "f1",
		Request: "add greeting",
		Plan:    &domain.Plan{Title: "t", Batches: []domain.Batch{b(1, "Done one"), b(2, "Broke two"), b(3, "Waiting three")}},
		State: domain.State{Steps: []domain.Step{
			{N: 1, Status: domain.StepGreen},
			{N: 2, Status: domain.StepFailed},
			{N: 3},
		}},
		Proofs: []domain.Proof{{Batch: 2, Failure: "ZZBOOMZZ expected 1 got 2"}},
	}
}

func TestPlannerPromptQueue(t *testing.T) {
	for _, mode := range []domain.Mode{"", domain.ModeEngineer} {
		f := queueFeature()
		f.Mode = mode
		if mode == domain.ModeEngineer {
			f.Design = &domain.Design{Criteria: []domain.Criterion{{ID: "R1", Text: "rule"}}}
		}
		f.ChangeNotes = []string{"OLDNOTE applied before", "QUEUEDFIRST do a", "QUEUEDSECOND do b"}
		f.ChangeNow = 2
		got := PlannerPrompt(f, "nxy", "")
		i1 := strings.Index(got, "1. QUEUEDFIRST do a")
		i2 := strings.Index(got, "2. QUEUEDSECOND do b")
		if i1 < 0 || i2 < i1 {
			t.Errorf("mode %q: queue not numbered in order:\n%s", mode, got)
		}
		if !strings.Contains(got, "plan now") || !strings.Contains(got, "newest") {
			t.Errorf("mode %q: no 'plan now' / newest-wins", mode)
		}
		ih := strings.Index(got, "OLDNOTE applied before")
		if ih < 0 || (i1 > 0 && ih > i1) {
			t.Errorf("mode %q: history missing or not apart and before the queue", mode)
		}
		if strings.Contains(got, "1. OLDNOTE") {
			t.Errorf("mode %q: history is numbered as queue", mode)
		}
		for _, want := range []string{"Waiting three", "Broke two", "keep", "ZZBOOMZZ expected 1 got 2", "replaced", "after 3"} {
			if !strings.Contains(got, want) {
				t.Errorf("mode %q: prompt lacks %q", mode, want)
			}
		}
		if strings.Contains(got, "3: Done one") {
			t.Errorf("mode %q: done batch listed as pending", mode)
		}
	}

	f := queueFeature()
	f.ChangeNotes = []string{"first note", "LASTNOTE only"}
	got := PlannerPrompt(f, "nxy", "")
	if !strings.Contains(got, "LASTNOTE only") || !strings.Contains(got, "first note") {
		t.Errorf("without ChangeNow the notes vanished:\n%s", got)
	}
	if strings.Contains(got, "1. LASTNOTE") || strings.Contains(got, "2. LASTNOTE") {
		t.Errorf("without ChangeNow the last note is numbered as a queue")
	}
}
