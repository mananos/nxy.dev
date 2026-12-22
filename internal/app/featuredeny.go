package app

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

// smallRouteOpen is true when `feature route small` is accepted now: the flow takes the small road
// from this phase and no batch ran yet.
func smallRouteOpen(f domain.Feature) bool {
	if plan.Ran(f) {
		return false
	}
	_, _, err := flow.Next(f.State, flow.Event{Kind: flow.RouteChosen, Small: true})
	return err == nil
}

// featureDeny is the refusal of a write to a versioned file while a feature is active: the reason, the
// next step, and only the exits that work in the phase of the feature. mainThread is false for a
// foreign subagent, which cannot take the exits that belong to the user's thread.
func featureDeny(names HostNames, f domain.Feature, mainThread bool) string {
	next := nextSituation(f)
	if f.Next.MainThread() && f.Next.Label() != "" {
		next = "next step " + next
	}
	var exits []string
	if smallRouteOpen(f) {
		exits = append(exits, "if it is a small change, `nxy feature route small --why \"<motivo>\"`")
	}
	if f.State.Phase == domain.PhaseApproval {
		exits = append(exits, "to change the plan, ask the user to press Cambiar")
	} else if changeAccepted(f) {
		exits = append(exits, "for extra changes ask the user to type "+names.Cmd(changeCommand)+" <what to change>")
	}
	if mainThread {
		exits = append(exits, "files git ignores can be written (except .git, .nxy, .claude and .env*)")
	}
	exits = append(exits, "to end the feature: `nxy feature stop`")
	return "nxy: feature " + f.ID + " is in progress — the main thread and its subagents do not write code, " +
		"because what is merged must be what was tested and reviewed; " + next + ". " + strings.Join(exits, "; ")
}
