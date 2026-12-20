package app

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/docs"
	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/goldentest"
	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/plan"
	"github.com/mananos/nxy.dev/v2/internal/review"
)

// shaLF is the sha256 of text with CRLF turned into LF, so Windows and Linux agree.
func shaLF(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// promptFeature is the fixed feature every prompt of the golden is built from.
func promptFeature() domain.Feature {
	return domain.Feature{
		ID:      "01GOLDENFEATURE",
		Request: "Add a greeting to the CLI.",
		Plan: &domain.Plan{
			Title:     "Greeting",
			Decisions: []domain.Decision{{ID: "D1", Scope: domain.ScopeRepo, Text: "Greetings live in internal/greet."}},
			Criteria:  []domain.Criterion{{ID: "R1", Text: "The CLI greets.", Test: domain.TestTDD}},
			Batches: []domain.Batch{{
				N:      1,
				Title:  "Greet",
				Covers: []string{"R1"},
				Change: []domain.Change{{At: "internal/greet/greet.go:1", What: "add Greet"}},
				Test:   domain.BatchTest{Kind: domain.BatchTestNew, Name: "TestGreet", Accept: "go test ./internal/greet/"},
				Risk:   domain.RiskLow,
			}},
		},
		Next:     domain.Action{Kind: domain.DispatchImplementer, Batch: 1},
		Review:   &domain.Review{Findings: []domain.Finding{{ID: "H1", Lens: "base", Severity: domain.SeverityHigh, Cause: domain.CauseChange, File: "internal/greet/greet.go", Line: 3, Title: "Greets nobody"}, {ID: "M1", Lens: "base", Severity: domain.SeverityMedium, Title: "Naming"}}, Chosen: []string{"H1", "M1"}},
		Affected: &domain.AffectedRun{Failure: "FAIL internal/greet"},
		Docs:     &domain.Docs{Docs: []domain.DocFile{{Path: "README.md", Lines: []domain.DocLine{{Line: 4, Text: "Run greet."}}}}},
	}
}

// rolePrompts are the prompts nxy injects into a role, by name, for the fixed feature.
func rolePrompts(t *testing.T, role string) map[string]string {
	t.Helper()
	const exe = "nxy"
	f := promptFeature()
	eng := f
	eng.Mode = domain.ModeEngineer
	eng.Design = &domain.Design{Criteria: f.Plan.Criteria}
	diffs := []review.FileDiff{{Path: "internal/greet/greet.go", Status: "M", Text: "@@ -1,1 +1,2 @@\n+func Greet() {}\n"}}
	out := map[string]string{}
	switch role {
	case "planner":
		out["planner"] = plan.PlannerPrompt(f, exe, "")
		out["planner-engineer"] = plan.PlannerPrompt(eng, exe, "")
	case "implementer":
		out["implementer"] = plan.ImplementerPrompt(f, exe, "")
		out["affectedfix"] = plan.AffectedFixPrompt(f, exe, "")
		out["fix"] = review.FixPrompt(f, exe, "")
	case "reviewer":
		for _, l := range review.Builtin() {
			out["lens-"+l.Name] = review.ReviewerPrompt(f, l, diffs, exe, "")
			out["isolated-"+l.Name] = review.IsolatedPrompt(f, l, diffs, []string{"/repo"}, "")
		}
		out["isolated-system"] = review.IsolatedSystemPrompt
	case "reviewer-quick":
		out["lens-base"] = review.ReviewerPrompt(f, review.Lens{Name: review.BaseLens}, diffs, exe, "")
		out["isolated-base"] = review.IsolatedPrompt(f, review.Lens{Name: review.BaseLens}, diffs, []string{"/repo"}, "")
	case "refuter":
		out["refuter"] = review.RefuterPrompt(f, exe)
	case "documenter":
		out["documenter"] = docs.DocumenterPrompt(f, exe)
	case "scout":
		out["scout"] = scoutPrompt("where is the greeting built?", exe)
		out["bootstrap"] = memory.BootstrapPrompt(nil, exe)
	default:
		t.Fatalf("role %q has no prompts in the golden test", role)
	}
	return out
}

// TestRolePromptsGolden fails when agents/<role>.md or a prompt nxy injects into a role changes
// without the golden being rewritten (NXY_WRITE_GOLDEN=1, then review the diff).
func TestRolePromptsGolden(t *testing.T) {
	root := goldentest.Root(t)
	cases := goldentest.Load(t, "prompts")
	seen := map[string]bool{}
	for _, c := range cases {
		var role string
		c.In(t, "role", &role)
		seen[role] = true
		t.Run(c.Name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(root, "agents", role+".md"))
			if err != nil {
				t.Fatalf("role %s: %v", role, err)
			}
			prompts := map[string]string{}
			for name, text := range rolePrompts(t, role) {
				prompts[name] = shaLF(text)
			}
			goldentest.Check(t, c, map[string]any{"agent": shaLF(string(raw)), "prompts": prompts})
		})
	}
	files, err := filepath.Glob(filepath.Join(root, "agents", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	var have []string
	for _, f := range files {
		role := strings.TrimSuffix(filepath.Base(f), ".md")
		have = append(have, role)
		if !seen[role] {
			t.Errorf("agents/%s.md has no case in the prompts golden", role)
		}
	}
	sort.Strings(have)
	for role := range seen {
		if i := sort.SearchStrings(have, role); i == len(have) || have[i] != role {
			t.Errorf("the prompts golden has a case for %s but agents/%s.md does not exist", role, role)
		}
	}
}
