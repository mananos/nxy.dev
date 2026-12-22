package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

const changeCommand = "change"

// changeWhen says when the change command works.
func changeWhen(names HostNames) string {
	return names.Cmd(changeCommand) + " anda desde los lotes (con lotes en curso queda en cola y se aplica al terminar el lote) hasta la documentación, " +
		"cuando los lotes ya terminaron; antes, en la aprobación del plan, usá Cambiar."
}

// changeCommand handles `/nxy:change <text>` typed by the user: once the batches are done, the
// text is a change note and the feature goes back to the planner, which adds batches. It reports
// whether the prompt was that command.
func (h Hooks) changeCommand(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	if ev.PromptFromAgent || ev.AgentID != "" || h.Store == nil || h.Repos == nil {
		return HookResponse{}, false
	}
	text, ok := commandRequest(ev.Prompt, h.Names.Cmd(changeCommand))
	if !ok {
		return HookResponse{}, false
	}
	if strings.TrimSpace(text) == "" {
		return HookResponse{Deny: "uso: " + h.Names.Cmd(changeCommand) + " <qué cambiar>"}, true
	}
	f, ok := h.activeFeature(ctx, ev)
	if !ok {
		return HookResponse{Deny: "no hay una feature activa para cambiar; " + changeWhen(h.Names)}, true
	}
	// The phase is read inside the transition: queue or replan is decided on what is stored there.
	var queueDeny string
	nf, _, err := h.advanceSteps(ctx, f.ID, func(x *domain.Feature) ([]flow.Event, error) {
		queueDeny = ""
		ev := flow.Event{Kind: flow.ChangeRequested, HasNote: true}
		switch changeMode(*x) {
		case changeApply:
			x.ChangeNotes = append(append([]string(nil), x.ChangeNotes...), text)
			return []flow.Event{ev}, nil
		case changeQueue:
			x.QueuedChanges = append(append([]string(nil), x.QueuedChanges...), text)
			queueDeny = queuedAviso(h.Names, *x, text)
			return nil, errSkipEvent
		case changeQueueReplan:
			x.QueuedChanges = append(append([]string(nil), x.QueuedChanges...), text)
			return []flow.Event{ev}, nil
		}
		return nil, errOutOfPhase
	})
	if err != nil {
		return HookResponse{Deny: "la feature " + f.ID + " está en " + string(f.State.Phase.Public()) + "; " + changeWhen(h.Names)}, true
	}
	if queueDeny != "" {
		return HookResponse{Deny: queueDeny}, true
	}
	r := HookResponse{Next: &Next{Feature: nf}}
	if nf.ChangeNow > 0 {
		r.Notice = replanNotice(nf.ChangeNow)
	}
	return r, true
}

var errOutOfPhase = errors.New("change out of phase")

// changeQueues is true when /nxy:change waits in the queue: batches running, or a replan over a plan
// that already ran.
func changeQueues(x domain.Feature) bool {
	p := x.State.Phase
	return (p == domain.PhaseRunningBatch && len(liveSteps(x.State)) > 0) ||
		(p == domain.PhasePlanning && len(x.State.Steps) > 0 && plan.Ran(x))
}

// changeAccepted is true in the states where /nxy:change is taken (applied or queued).
func changeAccepted(x domain.Feature) bool { return changeMode(x) != changeRefuse }

type changeKind int

const (
	changeRefuse changeKind = iota
	changeApply
	changeQueue
	changeQueueReplan
)

// changeMode is the single decision of what /nxy:change does in a state; changeCommand acts on it
// and changeAccepted derives from it.
func changeMode(x domain.Feature) changeKind {
	p := x.State.Phase
	switch {
	case flow.AfterBatches(p):
		return changeApply
	case changeQueues(x):
		return changeQueue
	case p == domain.PhaseBatchFailed, p == domain.PhaseBatchPause:
		return changeQueueReplan
	}
	return changeRefuse
}

// liveSteps are the batches running or being verified.
func liveSteps(s domain.State) []int {
	var out []int
	for _, st := range s.Steps {
		if st.Status == domain.StepRunning || st.Status == domain.StepVerifying {
			out = append(out, st.N)
		}
	}
	return out
}

func replanNotice(n int) string {
	if n == 1 {
		return "nxy: replanificando con 1 cambio"
	}
	return "nxy: replanificando con " + strconv.Itoa(n) + " cambios"
}

// queuedAviso is what the user sees when /nxy:change was queued: position, text, what it waits for
// and how to take it back.
func queuedAviso(names HostNames, f domain.Feature, text string) string {
	s := "nxy: cambio en cola, lugar " + strconv.Itoa(len(f.QueuedChanges)) + ": " + strings.TrimSpace(text) + ". "
	if live := liveSteps(f.State); f.State.Phase == domain.PhaseRunningBatch && len(live) > 0 {
		ns := make([]string, len(live))
		for i, n := range live {
			ns[i] = strconv.Itoa(n)
		}
		s += "Se aplica cuando terminen los lotes en curso (" + strings.Join(ns, ", ") + "); "
	} else {
		s += "Se aplica en el próximo replan, cuando termine el planificador en curso; "
	}
	return s + "los hechos no se rehacen. No se saca de la cola: para anularlo mandá otro " + names.Cmd(changeCommand) + " (por ejemplo 'ignorá el pedido " + strconv.Itoa(len(f.QueuedChanges)) + "')."
}
