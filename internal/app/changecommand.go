package app

import (
	"context"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/flow"
)

const changeCommand = "/nxy:change"

const changeWhen = "/nxy:change anda cuando los lotes ya terminaron (desde la verificación de lo afectado hasta la documentación); " +
	"antes, en la aprobación del plan, usá Cambiar."

// changeCommand handles `/nxy:change <text>` typed by the user: once the batches are done, the
// text is a change note and the feature goes back to the planner, which adds batches. It reports
// whether the prompt was that command.
func (h Hooks) changeCommand(ctx context.Context, ev HookEvent) (HookResponse, bool) {
	if ev.PromptFromAgent || ev.AgentID != "" || h.Store == nil || h.Repos == nil {
		return HookResponse{}, false
	}
	text, ok := commandRequest(ev.Prompt, changeCommand)
	if !ok {
		return HookResponse{}, false
	}
	if strings.TrimSpace(text) == "" {
		return HookResponse{Deny: "uso: " + changeCommand + " <qué cambiar>"}, true
	}
	f, ok := h.activeFeature(ctx, ev)
	if !ok {
		return HookResponse{Deny: "no hay una feature activa para cambiar; " + changeWhen}, true
	}
	if !flow.AfterBatches(f.State.Phase) {
		return HookResponse{Deny: "la feature " + f.ID + " está en " + string(f.State.Phase.Public()) + "; " + changeWhen}, true
	}
	nf, _, err := h.advanceWith(ctx, f.ID, flow.Event{Kind: flow.ChangeRequested, HasNote: true}, func(x *domain.Feature) error {
		x.ChangeNotes = append(append([]string(nil), x.ChangeNotes...), text)
		return nil
	})
	if err != nil {
		return HookResponse{Deny: "la feature " + f.ID + " está en " + string(f.State.Phase.Public()) + "; " + changeWhen}, true
	}
	return HookResponse{Next: &Next{Feature: nf}}, true
}
