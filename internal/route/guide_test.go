package route

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestGuideRules(t *testing.T) {
	g := Guide(domain.Feature{ID: "f1"}, "nxy")
	for _, want := range []string{"3 lecturas", "10k", "no deciden", "1)", "6)", "No sé", "visual"} {
		if !strings.Contains(g, want) {
			t.Errorf("guide lacks %q", want)
		}
	}
	if !strings.Contains(QuickGuide(domain.Feature{ID: "f1"}, "nxy"), "feature done") {
		t.Error("quick guide lacks feature done")
	}
}
