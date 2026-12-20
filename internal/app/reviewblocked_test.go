package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/plan"
)

// blockedFeature runs the lenses with "money" out of quota: base and api are saved, money is missing.
func blockedFeature(t *testing.T) (Hooks, *memStore, *fakeLensRunner, string) {
	t.Helper()
	r := newLensRunner(func(lens string, try int, req LensRequest) (LensReply, error) {
		if lens == "money" {
			return LensReply{}, &LensError{Kind: LensNoQuota, Msg: "usage limit reached"}
		}
		return answers(lens, try, req)
	})
	h, st, _ := isoHooks(r)
	id := reviewingFeature(t, h, st, false, "base", "api", "money")
	if _, err := h.RunLenses(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	// the quota is back for the retry
	r.fn = answers
	return h, st, r, id
}

func answerBlocked(h Hooks, st *memStore, id, answer string) domain.Feature {
	f := st.feats[id]
	h.Handle(context.Background(), askPost(f, plan.ReviewBlockedQuestion(id), answer))
	return st.feats[id]
}

func TestReviewBlockedByQuota(t *testing.T) {
	t.Run("stops, asks and keeps the saved lenses", func(t *testing.T) {
		_, st, _, id := blockedFeature(t)
		f := st.feats[id]
		if f.State.Phase != domain.PhaseReviewBlocked || f.Next.Kind != domain.AskDecision {
			t.Fatalf("phase = %s, next = %+v", f.State.Phase, f.Next)
		}
		if !strings.Contains(f.Review.Blocked, "usage limit reached") {
			t.Errorf("blocked = %q", f.Review.Blocked)
		}
		if !lensState(st, id, "base").Saved || !lensState(st, id, "api").Saved || lensState(st, id, "money").Saved {
			t.Errorf("lenses = %+v", f.Review.Lenses)
		}
	})

	t.Run("retry runs only the pending", func(t *testing.T) {
		h, st, r, id := blockedFeature(t)
		before := len(r.ran())
		f := answerBlocked(h, st, id, plan.Retry)
		if f.State.Phase != domain.PhaseReviewing || f.Review.Blocked != "" {
			t.Fatalf("phase = %s, blocked = %q", f.State.Phase, f.Review.Blocked)
		}
		if _, err := h.RunLenses(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		if got := r.ran()[before:]; len(got) != 1 || got[0] != "money" {
			t.Errorf("retry ran %v", got)
		}
		if st.feats[id].State.Phase == domain.PhaseReviewing || st.feats[id].State.Phase == domain.PhaseReviewBlocked {
			t.Errorf("the review did not close: %s", st.feats[id].State.Phase)
		}
	})

	t.Run("continue closes naming the missing lens", func(t *testing.T) {
		h, st, _, id := blockedFeature(t)
		f := answerBlocked(h, st, id, plan.Continue)
		if f.State.Phase == domain.PhaseReviewBlocked || f.State.Phase == domain.PhaseReviewing {
			t.Fatalf("phase = %s", f.State.Phase)
		}
		if !strings.Contains(f.Review.Warning, "money") {
			t.Errorf("the missing lens is not named: %q", f.Review.Warning)
		}
	})

	t.Run("stop ends", func(t *testing.T) {
		h, st, _, id := blockedFeature(t)
		f := answerBlocked(h, st, id, plan.Stop)
		if f.State.Phase != domain.PhaseDone || f.State.Outcome != domain.OutcomeStopped {
			t.Fatalf("state = %+v", f.State)
		}
	})

	t.Run("an unknown answer asks again", func(t *testing.T) {
		h, st, _, id := blockedFeature(t)
		f := answerBlocked(h, st, id, "quizás")
		if f.State.Phase != domain.PhaseReviewBlocked {
			t.Fatalf("phase = %s", f.State.Phase)
		}
	})
}
