package review

import (
	"fmt"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func declared(items ...domain.RiskItem) domain.RiskDecl {
	return domain.RiskDecl{Declared: true, Items: items}
}

func codes(a Assessment) map[string]Reason {
	m := map[string]Reason{}
	for _, r := range a.Reasons {
		m[r.Code] = r
	}
	return m
}

func goFiles(n int) []File {
	var fs []File
	for i := 0; i < n; i++ {
		fs = append(fs, File{Path: fmt.Sprintf("pkg/f%d.go", i), Content: "package x\n"})
	}
	return fs
}

func TestAssessSizeIndependent(t *testing.T) {
	one := Assess(domain.RiskLow, declared(), goFiles(1), nil, true)
	many := Assess(domain.RiskLow, declared(), goFiles(50), nil, true)
	if one.Tier != TierQuick || many.Tier != TierQuick {
		t.Fatalf("tiers %v %v, want quick", one.Tier, many.Tier)
	}
	if _, ok := codes(many)["no_risk_items"]; !ok {
		t.Fatalf("want no_risk_items: %+v", many.Reasons)
	}
	if one.Risk != domain.RiskLow {
		t.Fatalf("risk %v", one.Risk)
	}
}

func TestAssessRiskItem(t *testing.T) {
	a := Assess(domain.RiskLow, declared(domain.RiskItem{N: 2, Why: "auth", Raised: false}), goFiles(1), nil, true)
	if a.Tier != TierFull {
		t.Fatalf("tier %v", a.Tier)
	}
	r, ok := codes(a)["risk_item"]
	if !ok || r.Item != 2 {
		t.Fatalf("reasons %+v", a.Reasons)
	}
	if rank(a.Risk) < 1 {
		t.Fatalf("risk %v", a.Risk)
	}
	b := Assess(domain.RiskLow, declared(domain.RiskItem{N: 5, Why: "ci/x.yml", Raised: true}), nil, nil, true)
	if r := codes(b)["risk_item"]; r.Path != "ci/x.yml" || r.Item != 5 {
		t.Fatalf("raised %+v", b.Reasons)
	}
}

func TestAssessVisual(t *testing.T) {
	d := domain.RiskDecl{Declared: true, Visual: true, Items: []domain.RiskItem{{N: 6}}}
	a := Assess(domain.RiskLow, d, goFiles(3), nil, true)
	if a.Tier != TierQuick {
		t.Fatalf("tier %v", a.Tier)
	}
	if r, ok := codes(a)["visual"]; !ok || r.Item != 6 {
		t.Fatalf("reasons %+v", a.Reasons)
	}
}

func TestAssessPlanRisk(t *testing.T) {
	for _, p := range []domain.Risk{domain.RiskMedium, domain.RiskHigh} {
		a := Assess(p, declared(), goFiles(1), nil, true)
		if a.Tier != TierFull {
			t.Fatalf("%v tier %v", p, a.Tier)
		}
		if _, ok := codes(a)["plan_risk"]; !ok {
			t.Fatalf("%v reasons %+v", p, a.Reasons)
		}
		if rank(a.Risk) < rank(p) {
			t.Fatalf("risk %v", a.Risk)
		}
	}
}

func TestAssessUndeclared(t *testing.T) {
	a := Assess(domain.RiskLow, domain.RiskDecl{}, goFiles(1), nil, true)
	if a.Tier != TierFull {
		t.Fatalf("tier %v", a.Tier)
	}
	if _, ok := codes(a)["risk_undeclared"]; !ok {
		t.Fatalf("reasons %+v", a.Reasons)
	}
	if rank(a.Risk) < 1 {
		t.Fatalf("risk %v", a.Risk)
	}
}

func TestAssessLens(t *testing.T) {
	sel := []Selected{{Lens: Lens{Name: "base", Always: true}}}
	if a := Assess(domain.RiskLow, declared(), goFiles(1), sel, true); a.Tier != TierQuick {
		t.Fatalf("base lens: %v", a.Tier)
	}
	sel = append(sel, Selected{Lens: Lens{Name: "security"}, Files: []string{"auth.go"}})
	a := Assess(domain.RiskLow, declared(), goFiles(1), sel, true)
	if a.Tier != TierFull {
		t.Fatalf("tier %v", a.Tier)
	}
	if r := codes(a)["lens"]; r.Lens != "security" || r.Path != "auth.go" {
		t.Fatalf("reasons %+v", a.Reasons)
	}
	if a.Risk != domain.RiskHigh {
		t.Fatalf("risk %v", a.Risk)
	}
}

func TestAssessFailClosed(t *testing.T) {
	cases := []struct {
		code string
		file File
	}{
		{"unread", File{Path: "a.go", Unread: true}},
		{"empty_content", File{Path: "a.go"}},
		{"binary_content", File{Path: "a.bin", Content: "ab\x00cd"}},
		{"binary_content", File{Path: "b.bin", Content: "ab\xffcd"}},
		{"active_doc", File{Path: "agents/x.md", Content: "# hi"}},
		{"active_doc", File{Path: "internal/review/README.md", Content: "# hi"}},
		{"active_doc", File{Path: "CLAUDE.md", Content: "# hi"}},
	}
	for _, c := range cases {
		a := Assess(domain.RiskLow, declared(), []File{c.file}, nil, true)
		if a.Tier != TierFull {
			t.Errorf("%s %s: tier %v", c.code, c.file.Path, a.Tier)
			continue
		}
		r, ok := codes(a)[c.code]
		if !ok || r.Path != c.file.Path {
			t.Errorf("%s: reasons %+v", c.code, a.Reasons)
		}
		if rank(a.Risk) < 1 {
			t.Errorf("%s: risk %v", c.code, a.Risk)
		}
	}
	a := Assess(domain.RiskLow, declared(), goFiles(1), nil, false)
	if a.Tier != TierFull {
		t.Fatalf("diff unavailable: %v", a.Tier)
	}
	if _, ok := codes(a)["diff_unavailable"]; !ok {
		t.Fatalf("reasons %+v", a.Reasons)
	}
}

func TestAssessDocOutsideOperationalStaysQuick(t *testing.T) {
	fs := []File{{Path: "docs/guide.md", Content: "# x"}, {Path: "README.md", Content: "# y"}}
	if a := Assess(domain.RiskLow, declared(), fs, nil, true); a.Tier != TierQuick {
		t.Fatalf("tier %v: %+v", a.Tier, a.Reasons)
	}
	del := []File{{Path: "pkg/old.go", Deleted: true}}
	if a := Assess(domain.RiskLow, declared(), del, nil, true); a.Tier != TierQuick {
		t.Fatalf("deleted: %v: %+v", a.Tier, a.Reasons)
	}
}

func TestAssessReasonsDedupedAndSorted(t *testing.T) {
	d := declared(domain.RiskItem{N: 3}, domain.RiskItem{N: 3}, domain.RiskItem{N: 1})
	a := Assess(domain.RiskMedium, d, nil, nil, true)
	n := 0
	for _, r := range a.Reasons {
		if r.Code == "risk_item" && r.Item == 3 {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("dups: %+v", a.Reasons)
	}
	for i := 1; i < len(a.Reasons); i++ {
		p, q := a.Reasons[i-1], a.Reasons[i]
		if p.Code > q.Code {
			t.Fatalf("unsorted: %+v", a.Reasons)
		}
	}
}

func TestTierOf(t *testing.T) {
	if TierOf(nil) != TierFull {
		t.Fatal("no reasons must fail closed to full")
	}
	if TierOf([]Reason{{Code: "no_risk_items"}}) != TierQuick {
		t.Fatal("no_risk_items quick")
	}
	if TierOf([]Reason{{Code: "visual", Item: 6}}) != TierQuick {
		t.Fatal("visual quick")
	}
	if TierOf([]Reason{{Code: "no_risk_items"}, {Code: "unread", Path: "a"}}) != TierFull {
		t.Fatal("unread full")
	}
	if TierOf([]Reason{{Code: "something_new"}}) != TierFull {
		t.Fatal("unknown code full")
	}
}

func TestClassifyFile(t *testing.T) {
	if got := ClassifyFile(File{Path: "pkg/a.go", Content: "package a"}); len(got) != 0 {
		t.Fatalf("clean: %+v", got)
	}
	if got := ClassifyFile(File{Path: "pkg/a.go", Deleted: true}); len(got) != 0 {
		t.Fatalf("deleted: %+v", got)
	}
	got := ClassifyFile(File{Path: "commands/x.md", Unread: true})
	if len(got) != 2 {
		t.Fatalf("unread doc: %+v", got)
	}
	if got := ClassifyFile(File{Path: "docs/x.md", Content: "x"}); len(got) != 0 {
		t.Fatalf("docs: %+v", got)
	}
}
