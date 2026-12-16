package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestBatchMissingBlocks(t *testing.T) {
	h, st := flowHooks(false)
	ctx := context.Background()
	id := runningFeature(t, h, 1)
	h.Handle(ctx, agentEv("PreToolUse", roleImplementer))
	setProof(st, id, domain.Proof{Batch: 1, Missing: "falta docker compose; hay docker-compose"})
	r := h.Handle(ctx, agentEv("PostToolUse", roleImplementer))
	got := st.feats[id]
	if got.State.Phase != domain.PhaseBatchFailed || r.Next == nil || r.Next.Feature.Next.Kind != domain.AskDecision {
		t.Fatalf("stored = %+v response = %+v", got.State, r)
	}
	if len(got.State.Steps) > 0 && got.State.Steps[0].Attempt != 0 {
		t.Errorf("retried automatically: %+v", got.State.Steps)
	}
	body := got.ProofOf(1).Failure
	for _, want := range []string{"falta docker compose; hay docker-compose", "Reintentar", "nxy change"} {
		if !strings.Contains(body, want) {
			t.Errorf("failure lacks %q: %q", want, body)
		}
	}
}
