package filter

import (
	"strings"
	"testing"
)

func TestTrimPipeFilter(t *testing.T) {
	for command, want := range map[string]string{
		"go test ./...":                   "go-test",
		"cd api && go test -run X ./...":  "go-test",
		"go build ./...":                  "go-build",
		"cargo test":                      "cargo-test",
		"pytest -v":                       "pytest",
		"tsc --noEmit":                    "tsc",
		"npx tsc --noEmit":                "tsc",
		"npx vitest run":                  "vitest",
		"ruff check .":                    "ruff-check",
		"mypy src":                        "mypy",
		"make":                            "",
		"":                                "",
		"go build ./... && go test ./...": "",
		"go test ./... | grep FAIL":       "",
		"cat go-test.log":                 "",
		"git log":                         "",
	} {
		if got := PipeFilter(command); got != want {
			t.Errorf("PipeFilter(%q) = %q, want %q", command, got, want)
		}
	}
}

func TestTrimKeeps(t *testing.T) {
	lines := append(numbered("--- PASS: TestCase%d (0.00s)", 1, 100),
		"--- FAIL: TestTotal (0.00s)", "    cart_test.go:7: Total = 1, want 2", "src/a.go:3:1: error 10", "FAIL")
	long := strings.Join(lines, "\n")
	errors := "--- FAIL: TestTotal (0.00s)\n  cart_test.go:7: Total = 1, want 2\nsrc/a.go:3:1: error 10\nFAIL"

	if !Keeps(long, errors, true) {
		t.Error("a cut with every error is refused")
	}
	for name, other := range map[string]string{
		"without one":      strings.Replace(errors, "cart_test.go:7: Total = 1, want 2", "", 1),
		"with one changed": strings.Replace(errors, "error 10", "error 1", 1),
		"empty":            "  \n",
	} {
		if Keeps(long, other, true) {
			t.Errorf("%s: kept", name)
		}
	}
	pytest := strings.Join(append(numbered("tests/test_a.py::test_%d PASSED", 1, 100),
		"FAILED tests/test_a.py::test_total", "    esperaba 22", "    recibió 21"), "\n")
	if Keeps(pytest, "FAILED tests/test_a.py::test_total\n    esperaba 22", true) {
		t.Error("a cut without a detail of the error is kept")
	}
	twice := strings.Join(append(numbered("--- PASS: TestCase%d (0.00s)", 1, 100),
		"FAIL a", "  igual", "  uno", "FAIL b", "  igual", "  dos"), "\n")
	if Keeps(twice, "FAIL a\n  igual\n  uno\nFAIL b\n  dos", true) {
		t.Error("a cut with one of two equal lines is kept")
	}
	clean := strings.Join(numbered("paso %d", 1, 100), "\n")
	if Keeps(clean, "listo", true) {
		t.Error("a failure with no error to recognize is cut")
	}
	if !Keeps(clean, "listo", false) {
		t.Error("an output without errors is not cut")
	}
	if Keeps("FAIL\nuno", "FAIL", true) {
		t.Error("a short output is cut")
	}
}
