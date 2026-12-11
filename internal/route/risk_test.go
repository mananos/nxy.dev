package route

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func TestParseRisk(t *testing.T) {
	d, err := ParseRisk("Risk: none")
	if err != nil || !d.Declared || len(d.Items) != 0 || d.Fires() {
		t.Fatalf("none: %+v %v", d, err)
	}
	d, err = ParseRisk("risk: item 3 (cambia el contrato); item 4 (lock)")
	want := []domain.RiskItem{{N: 3, Why: "cambia el contrato"}, {N: 4, Why: "lock"}}
	if err != nil || !d.Declared || !reflect.DeepEqual(d.Items, want) || d.Visual || !d.Fires() {
		t.Fatalf("two: %+v %v", d, err)
	}
	d, err = ParseRisk("Risk: item 6 (solo CSS)")
	if err != nil || !d.Visual || d.Fires() || !d.Has(6) {
		t.Fatalf("visual: %+v %v", d, err)
	}
	d, err = ParseRisk("Risk: item 6 (a); item 2 (b)")
	if err != nil || d.Visual || !d.Fires() {
		t.Fatalf("mixed: %+v %v", d, err)
	}
	for _, bad := range []string{"", "none", "Risk:", "Risk: maybe", "Risk: item 0 (x)", "Risk: item 7 (x)", "Risk: item x (y)", "Risk: item 2", "Risk: item 2 ()", "Risk: none; item 1 (x)", "Risk: item 1 (a);"} {
		if _, err := ParseRisk(bad); err == nil || !strings.Contains(err.Error(), "Risk: item N (motivo)") {
			t.Fatalf("%q must fail with the format: %v", bad, err)
		}
	}
}
