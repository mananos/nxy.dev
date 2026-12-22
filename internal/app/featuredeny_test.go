package app

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
)

func TestFeatureDenyExitsByPhase(t *testing.T) {
	for _, p := range domain.Phases {
		st := domain.State{Phase: p}
		if p == domain.PhaseRunningBatch {
			st.Steps = []domain.Step{{N: 1, Status: domain.StepRunning}}
		}
		f := domain.Feature{ID: "F1", State: st}
		for _, main := range []bool{true, false} {
			msg := featureDeny(testNames, f, main)
			if !strings.Contains(msg, "do not write code") || !strings.Contains(msg, "tested and reviewed") ||
				!strings.Contains(msg, "`nxy feature stop`") {
				t.Errorf("%s: missing reason or stop: %q", p, msg)
			}
			if strings.Contains(msg, "gate once") {
				t.Errorf("%s: offers gate once: %q", p, msg)
			}
			_, _, err := flow.Next(st, flow.Event{Kind: flow.RouteChosen, Small: true})
			if got := strings.Contains(msg, "feature route small"); got != (err == nil) {
				t.Errorf("%s: route small shown=%v, flow accepts=%v", p, got, err == nil)
			}
			if got := strings.Contains(msg, "/nxy:change"); got != changeAccepted(f) {
				t.Errorf("%s: /nxy:change shown=%v, accepted=%v", p, got, changeAccepted(f))
			}
			if got := strings.Contains(msg, "Cambiar"); got != (p == domain.PhaseApproval) {
				t.Errorf("%s: Cambiar shown=%v", p, got)
			}
			if got := strings.Contains(msg, "git ignores"); got != main {
				t.Errorf("%s: ignored exit shown=%v, main=%v", p, got, main)
			}
		}
	}
}

func TestFeatureDenyNoSmallRouteOnceBatchRan(t *testing.T) {
	f := domain.Feature{ID: "F1", State: domain.State{Phase: domain.PhasePlanning,
		Steps: []domain.Step{{N: 1, Status: domain.StepGreen}}}}
	if msg := featureDeny(testNames, f, true); strings.Contains(msg, "feature route small") {
		t.Errorf("deny = %q", msg)
	}
}
