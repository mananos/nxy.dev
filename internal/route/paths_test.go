package route

import (
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestRaiseByPaths(t *testing.T) {
	m := map[string]int{".github/**": 5, "go.mod": 5, "**/migrations/**": 1, "**/auth/**": 2, "docker-compose*.yml": 5, "zero": 0}
	none := domain.RiskDecl{Declared: true}
	got := RaiseByPaths(none, []string{"internal/x.go", "README.md", "zero"}, m)
	if len(got.Items) != 0 || !got.Declared {
		t.Fatalf("nothing: %+v", got)
	}
	got = RaiseByPaths(none, []string{".github/workflows/ci.yml", "sub/go.mod", "db/migrations/001.sql", "app/auth/login.go", "docker-compose.dev.yml"}, m)
	for _, n := range []int{5, 1, 2} {
		if !got.Has(n) {
			t.Fatalf("missing %d: %+v", n, got)
		}
	}
	for _, it := range got.Items {
		if !it.Raised || it.Why == "" {
			t.Fatalf("raised item needs Raised and the file: %+v", it)
		}
	}
	if !got.Fires() {
		t.Fatal("must fire")
	}
	// never lowers: declared items stay, the visual flag drops once something else is raised
	vis := domain.RiskDecl{Declared: true, Visual: true, Items: []domain.RiskItem{{N: 6, Why: "css"}}}
	got = RaiseByPaths(vis, []string{"go.mod"}, m)
	if got.Visual || !got.Has(6) || !got.Has(5) || !got.Fires() {
		t.Fatalf("visual raised: %+v", got)
	}
	same := RaiseByPaths(vis, []string{"a.css"}, m)
	if !same.Visual || len(same.Items) != 1 {
		t.Fatalf("no paths, no change: %+v", same)
	}
	// an item already declared is not duplicated and keeps its reason
	decl := domain.RiskDecl{Declared: true, Items: []domain.RiskItem{{N: 5, Why: "mi motivo"}}}
	got = RaiseByPaths(decl, []string{"go.mod"}, m)
	if len(got.Items) != 1 || got.Items[0].Why != "mi motivo" || got.Items[0].Raised {
		t.Fatalf("dedupe: %+v", got)
	}
	// input is not mutated
	if len(decl.Items) != 1 || len(none.Items) != 0 {
		t.Fatal("input mutated")
	}
}
