package review

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

func headings(p string) []string {
	var out []string
	for _, l := range strings.Split(p, "\n") {
		if strings.HasPrefix(l, "## ") {
			out = append(out, l)
		}
	}
	return out
}

func isolatedFeature() domain.Feature {
	f := testFeature()
	f.Mode = domain.ModeEngineer
	f.Plan.Decisions = append(f.Plan.Decisions, domain.Decision{ID: "D1", Scope: domain.ScopeTask, Text: "en inglés"})
	f.SetProof(domain.Proof{Batch: 1, Red: &domain.Run{Exit: 1, CodeFirst: []string{"internal/x/x.go"}}})
	return f
}

func TestIsolatedPrompt(t *testing.T) {
	diffs := []FileDiff{{Path: "a.go", Status: "M", Text: "@@ -1 +1 @@\n+x\n"}}
	dirs := []string{"/abs/repo-one", "/abs/repo-two"}
	mem := "K1: usar tabs"
	for _, tc := range []struct {
		name string
		lens Lens
	}{
		{"base", Lens{Name: BaseLens, Title: "Base", Body: "cuerpo"}},
		{"contract", Lens{Name: "contract", Title: "Contract", Body: "cuerpo"}},
		{"api", Lens{Name: "api", Title: "API", Body: "cuerpo", Repos: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := isolatedFeature()
			agent := ReviewerPrompt(f, tc.lens, diffs, "nxy", mem)
			iso := IsolatedPrompt(f, tc.lens, diffs, dirs, mem)
			have := strings.Join(headings(iso), "\n")
			for _, h := range headings(agent) {
				if h == "## How to save" {
					continue
				}
				if !strings.Contains(have, h) {
					t.Errorf("the isolated prompt lacks the section %q", h)
				}
			}
			for _, bad := range []string{"review save", "<<'JSON'", "How to save", "$OutputEncoding"} {
				if strings.Contains(iso, bad) {
					t.Errorf("the isolated prompt has %q", bad)
				}
			}
			for _, want := range []string{"/abs/repo-one", "/abs/repo-two", "reply with only the JSON", "haceme un saludo", "K1: usar tabs", "teaches", "a.go", `"lens" must be "` + tc.lens.Name + `"`} {
				if !strings.Contains(iso, want) {
					t.Errorf("the isolated prompt lacks %q", want)
				}
			}
			if tc.name == "base" {
				for _, want := range []string{"R1: saluda", "R2: README", "D1", "Red after code", "internal/x/x.go"} {
					if !strings.Contains(iso, want) {
						t.Errorf("the base isolated prompt lacks %q", want)
					}
				}
			} else if strings.Contains(iso, "R1: saluda") {
				t.Error("only the base pass gets the criteria")
			}
		})
	}
	if IsolatedSystemPrompt == "" || strings.Contains(IsolatedSystemPrompt, "\n") {
		t.Errorf("the system prompt must be one line: %q", IsolatedSystemPrompt)
	}
}

func TestIsolatedPromptCutFilesHaveLineRanges(t *testing.T) {
	big := FileDiff{Path: "big.go", Status: "M", Text: "@@ -1,2 +10,5 @@\n" + strings.Repeat("+x\n", MaxDiffLines+5)}
	p := IsolatedPrompt(testFeature(), Lens{Name: "api"}, []FileDiff{big}, []string{"/r"}, "")
	if !strings.Contains(p, "big.go") || !strings.Contains(p, "10-14") || !strings.Contains(p, "Read") {
		t.Errorf("cut file without its changed lines: %s", p)
	}
	if strings.Contains(p, "git diff") {
		t.Error("there is no git diff in the isolated run")
	}
}

func TestRetryPrompt(t *testing.T) {
	p := RetryPrompt([]string{"lens: must be \"api\"", "findings[0].title: is empty"}, `{"lens":"x"}`)
	for _, want := range []string{`lens: must be "api"`, "findings[0].title: is empty", `{"lens":"x"}`, "JSON"} {
		if !strings.Contains(p, want) {
			t.Errorf("retry prompt lacks %q", want)
		}
	}
}

func TestExtractJSON(t *testing.T) {
	obj := `{"lens":"api","findings":[]}`
	for name, in := range map[string]string{
		"alone":      obj,
		"spaces":     "\n  " + obj + "\n",
		"fence":      "```\n" + obj + "\n```",
		"json fence": "Here:\n```json\n" + obj + "\n```\nbye",
	} {
		if got := ExtractJSON(in); got != obj {
			t.Errorf("%s: got %q", name, got)
		}
	}
	got := ExtractJSON(obj)
	sub, err := Decode(strings.NewReader(got))
	if err != nil || sub.Lens != "api" {
		t.Errorf("decode: %v %+v", err, sub)
	}
	if _, err := Decode(strings.NewReader(ExtractJSON("not json"))); err == nil {
		t.Error("garbage must still fail the strict decode")
	}
}
