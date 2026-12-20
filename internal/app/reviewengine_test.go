package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/review"
)

// warnLenses is a Lenses whose user file is invalid: no lenses, only the warning.
type warnLenses struct{ warn string }

func (w warnLenses) User() ([]review.Lens, string)     { return nil, w.warn }
func (warnLenses) Repo(string) ([]review.Lens, string) { return nil, "" }

func TestPreReviewerClaudePDeniesLensWithoutFallback(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		engine   string
		fallback string
		deny     bool
	}{
		{"claude-p, pending, no fallback", domain.EngineClaudeP, "", true},
		{"claude-p, with fallback", domain.EngineClaudeP, "sin cuota", false},
		{"agent", domain.EngineAgent, "", false},
		{"empty engine", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, st := flowHooks(false)
			h.Exe = "/opt/nxy/nxy"
			id := reviewingFeature(t, h, st, false, "base")
			f := st.feats[id]
			f.Review.Engine = c.engine
			f.Review.Lenses[0].Fallback = c.fallback
			st.feats[id] = f
			ev := agentEv("PreToolUse", roleReviewer)
			ev.AgentPrompt = "feature " + id + " review base"
			r := h.Handle(ctx, ev)
			if c.deny {
				if !strings.Contains(r.Deny, "review lenses --feature "+id) {
					t.Fatalf("response = %+v", r)
				}
				if lensState(st, id, "base").Dispatched {
					t.Error("a denied lens was marked dispatched")
				}
				return
			}
			if r.Deny != "" || r.Prompt == "" {
				t.Fatalf("response = %+v", r)
			}
		})
	}
}

func TestPrepareReviewInvalidEngineKeepsWarning(t *testing.T) {
	ctx := context.Background()
	f := domain.Feature{ProjectDir: "/p", Risk: domain.RiskDecl{Declared: true}, Plan: &domain.Plan{Batches: []domain.Batch{{Risk: domain.RiskLow}}}}

	h, _ := flowHooks(false)
	h.Changes = fakeChanges{changed: []string{"cmd/main.go"}}
	h.Lenses = warnLenses{"lente rota"}
	h.ReviewEngine = fixedEngine{engine: domain.EngineAgent, warn: "review.engine inválido"}
	rv := h.prepareReview(ctx, f)
	if rv.Engine != domain.EngineAgent || rv.Warning != "lente rota; review.engine inválido" {
		t.Errorf("invalid engine with a warning: engine %q warning %q", rv.Engine, rv.Warning)
	}

	h.Lenses = nil
	rv = h.prepareReview(ctx, f)
	if rv.Engine != domain.EngineAgent || rv.Warning != "review.engine inválido" {
		t.Errorf("invalid engine alone: engine %q warning %q", rv.Engine, rv.Warning)
	}

	h.Lenses = warnLenses{"lente rota"}
	h.ReviewEngine = fixedEngine{engine: domain.EngineClaudeP}
	rv = h.prepareReview(ctx, f)
	if rv.Engine != domain.EngineClaudeP || rv.Warning != "lente rota" {
		t.Errorf("valid engine: engine %q warning %q", rv.Engine, rv.Warning)
	}
}
