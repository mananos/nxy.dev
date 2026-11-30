package views

import (
	"github.com/mananos/nxy.dev/v2/internal/design"
	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// EngineerIn is what the engineer screen needs. Draw turns a d2 source into a drawn diagram; the
// provider backs it with d2 and a cache, so the builder stays pure.
type EngineerIn struct {
	FeatureIn
	Draw func(src string) Diagram
	// Waiting are the questions the hook holds in the TUI; the one of the current fork gives AskID.
	Waiting []domain.PendingAsk
}

// BuildEngineer builds the engineer mode screen; false when the feature has no design.
func BuildEngineer(in EngineerIn) (Engineer, bool) {
	d := in.Feature.Design
	if d == nil {
		return Engineer{}, false
	}
	draw := func(src string) Diagram {
		if src == "" || in.Draw == nil {
			return Diagram{Source: src, Lines: []string{}}
		}
		g := in.Draw(src)
		if g.Lines == nil {
			g.Lines = []string{}
		}
		return g
	}
	out := Engineer{
		Feature: Header(in.FeatureIn), Agenda: []EngFork{}, Options: []EngOption{},
		Today: draw(d.Today), Other: "Otra: escribila en el chat",
	}
	choice, decID := map[string]string{}, map[string]string{}
	for _, dec := range d.Decisions {
		if dec.Fork != "" {
			choice[dec.Fork], decID[dec.Fork] = dec.Text, dec.ID
		}
	}
	var cur *domain.Fork
	for i, fk := range d.Agenda {
		e := EngFork{ID: fk.ID, Title: fk.Title}
		switch fk.Status {
		case domain.ForkDecided:
			e.Status, e.Choice = ForkDecided, choice[fk.ID]
			if in.Feature.State.Phase == domain.PhaseDesigning {
				what := fk.ID
				if id := decID[fk.ID]; id != "" {
					what = id
				}
				e.Reopen = Action{
					ID: "reopen-" + fk.ID, Label: "Reabrir " + fk.ID,
					Argv:    []string{"nxy", "action", "reopen", "--feature", in.Feature.ID, "--fork", fk.ID},
					Confirm: "Reabrir " + fk.ID + ": se borra " + what,
				}
			}
		case domain.ForkDelegated:
			e.Status, e.Choice = ForkDecided, "la decide el planner"
		default:
			e.Status = ForkPending
			if fk.ID == d.Current {
				e.Status = ForkCurrent
				cur = &d.Agenda[i]
			}
		}
		out.Agenda = append(out.Agenda, e)
	}
	if cur == nil {
		return out, true
	}
	out.Current, out.Question, out.Opinion = cur.ID, cur.Question, cur.Opinion
	if out.Question == "" {
		out.Question = cur.Title
	}
	row := waitingRow(in.Feature, in.Waiting, []string{design.ForkQuestion(in.Feature.ID, cur.ID)})
	if row != nil {
		out.AskID = row.ID
	}
	if d.Pending != nil && d.Pending.Fork == cur.ID {
		out.Pending = d.Pending.Text
	}
	if design.ValidPick(d) {
		out.Picked = d.Pick.Label
	}
	for i, o := range cur.Options {
		key := o.Key
		if key == "" {
			key = string(rune('A' + i))
		}
		argv := decideArgv(row, o.Label)
		if row == nil {
			argv = []string{"nxy", "action", "pick", "--feature", in.Feature.ID, "--fork", cur.ID, "--option", o.Label}
		}
		out.Options = append(out.Options, EngOption{
			Key: key, Label: o.Label, Summary: o.Summary, Pros: nonNilStrings(o.Pros), Cons: nonNilStrings(o.Cons),
			Touches: o.Touches, Diagram: draw(o.D2),
			Action: Action{ID: "decide-" + key, Label: o.Label, Argv: argv},
		})
	}
	return out, true
}
