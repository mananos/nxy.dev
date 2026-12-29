package filter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filler is passing output that goes between two failures.
func filler(n int) []string { return numbered("  ✓ passing case %d (1 ms)", 1, n) }

// TestTrimKeepsEveryFailure: several failures with the same messages and
// different details get to the model, each with its name, values and place.
func TestTrimKeepsEveryFailure(t *testing.T) {
	join := func(parts ...[]string) string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return strings.Join(out, "\n") + "\n"
	}
	check := func(t *testing.T, command, output string, times map[string]int) {
		t.Helper()
		got := Trim(command, output, true, trimGap)
		accounted(t, got)
		if got.Read >= got.Total {
			t.Errorf("not trimmed: %d lines", got.Total)
		}
		for line, n := range times {
			if have := strings.Count(got.Text, line); have < n {
				t.Errorf("%q is %d times, want %d\n%s", line, have, n, got.Text)
			}
		}
	}

	t.Run("TAP of node --test", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("testdata", "trim", "node_tap_fail.txt"))
		if err != nil {
			t.Fatal(err)
		}
		check(t, "node --test", strings.ReplaceAll(string(raw), "\r\n", "\n"), map[string]int{
			"not ok 3 - cart total case 3": 1, "not ok 21 - cart total case 21": 1, "not ok 38 - cart total case 38": 1,
			"6 !== 7": 1, "42 !== 43": 1, "76 !== 77": 1, "expected: 7\n": 1, "expected: 43\n": 1, "expected: 77\n": 1,
			`fail.test.js:4:3`: 3, `fail.test.js:5:12`: 3,
		})
	})

	t.Run("a TAP failure is its own line, also far from any other", func(t *testing.T) {
		lines := func(mark string) []string {
			return []string{mark, "  ---", "  duration_ms: 1", "  ..."}
		}
		output := join(filler(100), lines("not ok 7 - the cart adds up"), filler(100),
			lines("not ok 8 - later # TODO"), lines("not ok 9 - never # SKIP"), filler(100))
		got := Trim("npm test", output, false, trimGap)
		holds(t, got.Text, "not ok 7 - the cart adds up")
		for _, gone := range []string{"not ok 8", "not ok 9"} {
			if strings.Contains(got.Text, gone) {
				t.Errorf("%q is not an error\n%s", gone, got.Text)
			}
		}
	})

	t.Run("two tracebacks", func(t *testing.T) {
		traceback := func(n int) []string {
			return []string{"Traceback (most recent call last):",
				fmt.Sprintf(`  File "shop/cart%d.py", line %d0, in total`, n, n),
				fmt.Sprintf("    return add%d(lines)", n),
				fmt.Sprintf(`  File "shop/add%d.py", line %d1, in add`, n, n),
				"    raise ValueError(value)",
				"ValueError: bad value"}
		}
		check(t, "python -m unittest", join(filler(100), traceback(1), filler(100), traceback(2), filler(100)), map[string]int{
			`"shop/cart1.py", line 10`: 1, `"shop/add1.py", line 11`: 1,
			`"shop/cart2.py", line 20`: 1, `"shop/add2.py", line 21`: 1, "return add2(lines)": 1,
		})
	})

	t.Run("two failures of go test", func(t *testing.T) {
		failure := func(name string, got int) []string {
			return []string{"=== RUN   " + name, "    cart_test.go:7: wrong total", fmt.Sprintf("        got %d", got), "--- FAIL: " + name + " (0.00s)"}
		}
		passing := numbered("--- PASS: TestCase%d (0.00s)", 1, 100)
		check(t, "go test -v ./...", join(passing, failure("TestOne", 11), passing, failure("TestTwo", 22), passing), map[string]int{
			"--- FAIL: TestOne": 1, "--- FAIL: TestTwo": 1, "got 11": 1, "got 22": 1, "cart_test.go:7: wrong total": 2,
		})
	})

	t.Run("two failures of jest", func(t *testing.T) {
		failure := func(name string, expected, line int) []string {
			return []string{"  ● cart › " + name, "", "    expect(received).toBe(expected) // Object.is equality", "",
				fmt.Sprintf("    Expected: %d", expected), "    Received: 0", "",
				"      at Object.toBe (cart.test.js:" + fmt.Sprint(line) + ":20)", ""}
		}
		check(t, "npx jest", join(filler(100), failure("first", 11, 3), filler(100), failure("second", 22, 9), filler(100)), map[string]int{
			"● cart › first": 1, "● cart › second": 1, "Expected: 11": 1, "Expected: 22": 1, "cart.test.js:3:20": 1, "cart.test.js:9:20": 1,
		})
	})

	t.Run("two failures of pytest", func(t *testing.T) {
		failure := func(name string, line int) []string {
			return []string{"_________________________________ " + name + " _________________________________", "",
				"    def " + name + "():", "        value = total()", "        doubled = value * 2",
				">       assert doubled == 2", "E       assert 4 == 2", "", fmt.Sprintf("tests/test_cart.py:%d: AssertionError", line)}
		}
		passing := numbered("tests/test_cart.py::test_%d PASSED   [ 10%%]", 1, 100)
		check(t, "pytest -v", join(passing, failure("test_one", 5), passing, failure("test_two", 15), passing), map[string]int{
			"_ test_one _": 1, "_ test_two _": 1, "E       assert 4 == 2": 2, "test_cart.py:5: AssertionError": 1, "test_cart.py:15: AssertionError": 1,
		})
	})

	t.Run("more failures than keep their surroundings keep their details", func(t *testing.T) {
		var parts []string
		for i := 1; i <= 30; i++ {
			parts = append(append(parts, filler(30)...), fmt.Sprintf("not ok %d - case", i), "  ---",
				"  error: |-", "    Expected values to be strictly equal:", "", fmt.Sprintf("    %d !== %d", i, i+100), "  ...")
		}
		got := Trim("node --test", join(parts), true, trimGap)
		for i := 1; i <= 30; i++ {
			holds(t, got.Text, fmt.Sprintf("    %d !== %d\n", i, i+100))
		}
	})
}

// TestTrimOnlyNoise: only what is known to make noise is trimmed.
func TestTrimOnlyNoise(t *testing.T) {
	long := strings.Join(numbered("row %d of the output", 1, 400), "\n") + "\n"
	for _, command := range []string{
		"docker ps -a", "kubectl get pods", "sqlite3 a.db select", "node script.js", "python informe.py", "go run .",
		"npm ls --all", "go list ./...", "cargo metadata", "cargo run", "npm view react", "npm run dev", "npm run start",
		"./script.sh", "some-unknown-tool", "python -c 'print(1)'", "python -m http.server", "make run", "make logs",
		"make -n", "gradle dependencies", "./gradlew bootRun", "mvn dependency:tree", "dotnet run", "tsc --showConfig",
		"eslint --print-config a.js", "prettier src/a.js", "black --diff .", "pytest --collect-only", "npx jest --listTests",
		"npm test && cat coverage.txt", "go test ./... | sort", "make && node script.js", "cd x && docker logs api",
		"git status", "echo hola", "pnpm ls", "poetry run python informe.py", "npx cowsay hola",
	} {
		whole(t, command, long, false)
		if got := PipeFilter(command); got != "" {
			t.Errorf("PipeFilter(%q) = %q", command, got)
		}
	}
	for _, command := range []string{
		"go test ./...", "go build ./...", "go vet ./...", "go mod download", "cargo test", "cargo +nightly clippy",
		"npm install", "npm ci", "npm test", "npm run build", "npm run test:unit", "yarn", "yarn build", "pnpm -r test",
		"pnpm vitest run", "npx jest", "npx --yes tsc --noEmit", "node --test", "make", "make -j4 test", "make -C api build",
		"./gradlew test", "./gradlew :app:assembleDebug", "./mvnw -q -DskipTests package", `.\mvnw.cmd verify`, "python -m pytest -v",
		"python3 -m pip install -r requirements.txt", "pip install -e .", "poetry run pytest", "uv sync", "dotnet test",
		"eslint .", "prettier --check .", "ruff check .", "black .", "cd x && npm test", "CI=1 go test ./...",
		"export A=1; make test", "go build ./... && go test ./...", "rm -rf dist && npm run build", "npm test 2>&1 | tee out.log",
		"git fetch", "timeout 60 go test ./...", "cmake --build build", "composer install",
	} {
		if got := Trim(command, long, false, trimGap); got.Read >= got.Total {
			t.Errorf("%q was not trimmed", command)
		}
	}
}
