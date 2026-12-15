package app

import (
	"context"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/review"
)

// ReviewAssessment is what `nxy review assess --json` shows: the decision about the review of the
// active feature, the same one the flow takes.
type ReviewAssessment struct {
	Version   int             `json:"version"`
	Feature   string          `json:"feature"`
	Route     string          `json:"route,omitempty"`
	Tier      review.Tier     `json:"tier"`
	Risk      domain.Risk     `json:"risk"`
	Reasons   []review.Reason `json:"reasons"`
	ReviewDue bool            `json:"review_due"`
	Next      string          `json:"next,omitempty"`
}

// reviewDue says whether the feature gets a review. On the small road a declared "Risk: none" (risk
// not firing) closes without one, as in 2.8; everything else is reviewed, at the depth the
// assessment says. The affected run and AssessReview both use it.
func reviewDue(f domain.Feature, a review.Assessment) bool {
	if f.State.Quick && f.Risk.Declared && !f.Risk.Fires() && a.Tier == review.TierQuick {
		return false
	}
	return true
}

// AssessReview is read-only: it looks at the active feature (or id) and reports the review decision
// without changing anything. It fails when there is no active feature.
func (h Hooks) AssessReview(ctx context.Context, dir, id string) (ReviewAssessment, error) {
	f, err := h.routeTarget(ctx, dir, id)
	if err != nil {
		return ReviewAssessment{}, err
	}
	a, _, _ := h.assessReview(ctx, f)
	return ReviewAssessment{
		Version:   1,
		Feature:   f.ID,
		Route:     string(f.Route),
		Tier:      a.Tier,
		Risk:      a.Risk,
		Reasons:   a.Reasons,
		ReviewDue: reviewDue(f, a),
		Next:      string(f.Next.Kind),
	}, nil
}
