package sqlite

import (
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// A feature saved by a version that stored the background role with the plugin prefix reads with
// the neutral role in the three reads.
func TestFeatureOldBackgroundRole(t *testing.T) {
	s := mustOpen(t, dbPath(t))
	id, err := s.CreateFeature(ctx, domain.Feature{Background: "nxy:planner"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Feature(ctx, id)
	if err != nil || f.Background != "planner" {
		t.Errorf("Feature: background %q, %v", f.Background, err)
	}
	rows, err := s.FeatureRows(ctx, FeatureFilter{}, 0)
	if err != nil || len(rows) != 1 || rows[0].Feature.Background != "planner" {
		t.Errorf("FeatureRows: %+v, %v", rows, err)
	}
	seen := ""
	if err := s.Transition(ctx, id, func(g domain.Feature) (domain.Feature, error) {
		seen = g.Background
		return g, nil
	}); err != nil || seen != "planner" {
		t.Errorf("Transition: background %q, %v", seen, err)
	}
}
