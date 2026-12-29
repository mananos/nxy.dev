package filter

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var trimMark = regexp.MustCompile(`\[omitted (\d+)\]`)

func trimGap(n int) string { return fmt.Sprintf("[omitted %d]", n) }

// accounted checks that what is read plus what the gaps say is missing is the whole output.
func accounted(t *testing.T, got Trimmed) {
	t.Helper()
	missing := 0
	for _, m := range trimMark.FindAllStringSubmatch(got.Text, -1) {
		n, _ := strconv.Atoi(m[1])
		missing += n
	}
	if got.Read+missing != got.Total {
		t.Errorf("read %d + omitted %d != total %d\n%s", got.Read, missing, got.Total, got.Text)
	}
	if len(got.Shown) > 3 {
		t.Errorf("shown %d lines", len(got.Shown))
	}
}

func holds(t *testing.T, text string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if !strings.Contains(text, l) {
			t.Errorf("lost %q in\n%s", l, text)
		}
	}
}

func whole(t *testing.T, command, output string, failed bool) {
	t.Helper()
	got := Trim(command, output, failed, trimGap)
	if got.Text != output || got.Read != got.Total {
		t.Errorf("%q was trimmed: read %d of %d\n%s", command, got.Read, got.Total, got.Text)
	}
}

func numbered(format string, from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf(format, i))
	}
	return out
}

func TestTrim(t *testing.T) {
	tools := []struct {
		command, passing string
		failure          []string
		end              []string
	}{
		{"go test ./...", "--- PASS: TestCase%d (0.00s)",
			[]string{"--- FAIL: TestTotal (0.00s)", "    cart_test.go:7: Total = 1, want 2"}, []string{"ok  \tshop/other\t0.043s"}},
		{"go build ./...", "shop/pkg%d",
			[]string{"# shop/cart", "cart\\cart.go:3:41: undefined: q"}, []string{"exit status 1"}},
		{"cargo test", "test tests::case_%d ... ok",
			[]string{"thread 'tests::total' panicked at src/lib.rs:7:5:", "assertion `left == right` failed", "  left: 1", " right: 2"}, []string{"running 0 tests"}},
		{"npm test", "  ✓ case %d (2 ms)",
			[]string{"npm ERR! code ELIFECYCLE", "npm ERR! errno 1"}, []string{"Ran all suites."}},
		{"npx jest", "  ✓ adds %d (1 ms)",
			[]string{"  ● cart › total", "", "    expect(received).toBe(expected)", "", "    Expected: 2", "    Received: 1"}, []string{"Time:        1.2 s"}},
		{"pytest -v", "tests/test_cart.py::test_%d PASSED   [ 10%%]",
			[]string{"    def test_total():", ">       assert total(1, 2) == 2", "E       assert 1 == 2", "tests/test_cart.py:5: AssertionError"}, []string{"=== 1 failed, 300 passed in 0.50s ==="}},
		{"mvn test", "[INFO] Tests run: %d, Failures: 0, Errors: 0, Skipped: 0",
			[]string{"[ERROR] Tests run: 1, Failures: 1, Errors: 0, Skipped: 0", "[ERROR]   CartTest.total:12 expected:<2> but was:<1>"}, []string{"[INFO] Total time: 3.1 s"}},
		{"gradle build", "> Task :module%d:compileJava UP-TO-DATE",
			[]string{"e: file:///work/Cart.kt:3:1 Unresolved reference: q", "* What went wrong:", "Execution failed for task ':compileKotlin'."}, []string{"BUILD SUCCESSFUL in 4s"}},
		{"tsc --noEmit --listFiles", "node_modules/typescript/lib/lib%d.d.ts",
			[]string{"src/cart.ts(3,5): error TS2322: Type 'string' is not assignable to type 'number'."}, []string{"Done in 2.0s"}},
		{"dotnet build", "  Restored module%d.csproj (in 20 ms).",
			[]string{"Cart.cs(3,9): error CS0103: The name 'q' does not exist in the current context"}, []string{"Time Elapsed 00:00:02.10"}},
		{"make", "gcc -c -o obj/file%d.o src/file.c",
			[]string{"src/cart.c:5:3: error: 'q' undeclared (first use in this function)", "    5 |   q++;", "      |   ^", "make: *** [Makefile:4: cart.o] Error 1"}, []string{"make: Leaving directory 'shop'"}},
	}
	for _, tool := range tools {
		for _, where := range []string{"ok", "start", "middle", "end"} {
			t.Run(tool.command+"/"+where, func(t *testing.T) {
				var lines []string
				switch where {
				case "ok":
					lines = numbered(tool.passing, 1, 300)
				case "start":
					lines = append(append(lines, tool.failure...), numbered(tool.passing, 1, 300)...)
				case "middle":
					lines = append(append(numbered(tool.passing, 1, 150), tool.failure...), numbered(tool.passing, 151, 300)...)
				case "end":
					lines = append(numbered(tool.passing, 1, 300), tool.failure...)
				}
				lines = append(lines, tool.end...)
				failed := where != "ok"
				if failed {
					lines = append(lines, "", "Command exited with code 1")
				}
				got := Trim(tool.command, strings.Join(lines, "\n")+"\n", failed, trimGap)
				accounted(t, got)
				if got.Total != len(lines) || got.Read > 45 {
					t.Errorf("read %d of %d, the output has %d\n%s", got.Read, got.Total, len(lines), got.Text)
				}
				holds(t, got.Text, tool.end...)
				if failed {
					holds(t, got.Text, tool.failure...)
					holds(t, got.Text, "Command exited with code 1")
				}
				if len(got.Shown) == 0 {
					t.Error("nothing to show")
				}
			})
		}
	}

	t.Run("saved outputs", func(t *testing.T) {
		for _, c := range []struct {
			file, command string
			failed        bool
			keeps         []string
		}{
			{"go_fail.txt", "go test -v ./...", true, []string{"cart_test.go:7: Total = 1, want 2", "--- FAIL: TestCase01", "cart_test.go:49: Total = 20, want 40", "--- FAIL: TestCase20", "cart_test.go:93: Total = 40, want 80", "--- FAIL: TestCase40", "FAIL\tshop/cart"}},
			{"go_ok.txt", "go test -v ./...", false, []string{"PASS", "ok  \tshop/cart"}},
			{"cargo_fail.txt", "cargo test", true, []string{"test tests::case_33 ... FAILED", "panicked at src\\lib.rs:71:20:", "  left: 33", " right: 66", "test result: FAILED", "error: test failed"}},
		} {
			raw, err := os.ReadFile(filepath.Join("testdata", "trim", c.file))
			if err != nil {
				t.Fatal(err)
			}
			got := Trim(c.command, string(raw), c.failed, trimGap)
			accounted(t, got)
			holds(t, got.Text, c.keeps...)
			if got.Read >= got.Total*2/3 {
				t.Errorf("%s: read %d of %d\n%s", c.file, got.Read, got.Total, got.Text)
			}
		}
		raw, err := os.ReadFile(filepath.Join("testdata", "trim", "cargo_build_fail.txt"))
		if err != nil {
			t.Fatal(err)
		}
		whole(t, "cargo build", string(raw), true)
	})

	// Captured from node --test, npm, tsc and jest, with their folder renamed.
	t.Run("captured outputs of node", func(t *testing.T) {
		read := func(file string) string {
			raw, err := os.ReadFile(filepath.Join("testdata", "trim", file))
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}
		for _, c := range []struct {
			file, command string
			// whole says that keeping every failure leaves too little to save
			whole bool
			keeps []string
		}{
			{"node_fail.txt", "node --test", true, []string{"✖ cart total case 3 (", "✖ cart total case 21 (", "✖ cart total case 38 (",
				"6 !== 7", "42 !== 43", "76 !== 77", `test\fail.test.js:4:40`, `test\fail.test.js:22:41`, `test\fail.test.js:39:41`, "ℹ fail 3"}},
			{"jest_fail.txt", "npx jest --verbose", false, []string{"× cart total case 3 (", "× cart total case 21", "× cart total case 38",
				"● cart total case 3", "● cart total case 21", "● cart total case 38", "Expected: 7", "Received: 6", "Expected: 43",
				"Received: 42", "Expected: 77", "Received: 76", "jtest/cart.test.js:3:47", "jtest/cart.test.js:21:49",
				"jtest/cart.test.js:38:49", "Tests:       3 failed, 37 passed, 40 total"}},
		} {
			got := Trim(c.command, read(c.file), true, trimGap)
			accounted(t, got)
			holds(t, got.Text, c.keeps...)
			if !c.whole && got.Read >= got.Total {
				t.Errorf("%s was not trimmed: %d lines", c.file, got.Total)
			}
		}
		// short ones stay as they are
		whole(t, "node --test", read("node_ok.txt"), false)
		whole(t, "npm install", read("npm_install.txt"), false)
		whole(t, "npm run build", read("tsc_fail.txt"), true)
	})

	long := strings.Join(numbered("line %d of the output", 1, 400), "\n") + "\n"

	t.Run("short is whole", func(t *testing.T) {
		whole(t, "make", strings.Join(numbered("line %d", 1, 30), "\r\n")+"\r\n", false)
		whole(t, "make", "", false)
	})

	t.Run("what was asked to be read is whole", func(t *testing.T) {
		for _, command := range []string{
			"cat main.go", "cd sub && cat main.go", "sed -n 1,400p main.go", "git diff", "git -C sub show HEAD", "git log -p",
			"grep -rn total .", "ls -la", "/usr/bin/cat x", "rtk grep total .", "go test ./... 2>&1 | grep -v ok",
			"make | tail -300", "find . -name '*.go'", "Get-Content main.go", "echo a\ncat b",
		} {
			whole(t, command, long, false)
		}
		if got := Trim("git fetch", long, false, trimGap); got.Read >= got.Total {
			t.Error("git fetch does not ask to read anything")
		}
	})

	t.Run("failed with no error to recognize is whole", func(t *testing.T) {
		whole(t, "make", long+"\nCommand exited with code 2", true)
		whole(t, "make", long+"test result: ok. 3 passed; 0 failed\nCommand exited with code 2", true)
	})

	t.Run("saving almost nothing is whole", func(t *testing.T) {
		whole(t, "make", strings.Join(numbered("error: number %d", 1, 200), "\n"), true)
	})

	t.Run("no limit takes an error out", func(t *testing.T) {
		var lines []string
		for i := 1; i <= 500; i++ {
			lines = append(lines, numbered("step "+strconv.Itoa(i)+".%d", 1, 9)...)
			lines = append(lines, fmt.Sprintf("error: number %d", i))
		}
		got := Trim("make", strings.Join(lines, "\n"), true, trimGap)
		accounted(t, got)
		for i := 1; i <= 500; i++ {
			holds(t, got.Text, fmt.Sprintf("error: number %d\n", i)[:len(fmt.Sprintf("error: number %d", i))])
		}
		if got.Read >= got.Total/2 {
			t.Errorf("read %d of %d", got.Read, got.Total)
		}
	})

	t.Run("identical errors are counted", func(t *testing.T) {
		var lines []string
		for range 100 {
			lines = append(lines, "compiling", "linking", "packing", "signing", "error: no space left")
		}
		got := Trim("make", strings.Join(lines, "\n"), true, trimGap)
		accounted(t, got)
		if n := strings.Count(got.Text, "error: no space left"); n != 1 {
			t.Errorf("the error is %d times\n%s", n, got.Text)
		}
		holds(t, got.Text, "error: no space left (×100)")
	})

	t.Run("colors, CRLF and progress are cleaned", func(t *testing.T) {
		lines := []string{"\x1b[31;1merror\x1b[0m: broken pipe"}
		lines = append(lines, numbered("Progress (1): %d kB", 1, 200)...)
		lines = append(lines, numbered("Downloading from central: https://repo/error-%d.jar", 1, 100)...)
		lines = append(lines, "fetch 10%\rerror: checksum\rfetch 90%\rfetch done", "\x1b[32mBUILD\x1b[0m done")
		got := Trim("mvn package", strings.Join(lines, "\r\n")+"\r\n", true, trimGap)
		accounted(t, got)
		holds(t, got.Text, "error: broken pipe", "error: checksum", "fetch done", "BUILD done")
		for _, gone := range []string{"\x1b", "\r", "Progress (1)", "Downloading", "fetch 10%"} {
			if strings.Contains(got.Text, gone) {
				t.Errorf("%q stayed in\n%s", gone, got.Text)
			}
		}
	})

	t.Run("long lines are trimmed by size", func(t *testing.T) {
		output := strings.Join(numbered(strings.Repeat("x", 500)+" %d", 1, 40), "\n")
		got := Trim("make", output, false, trimGap)
		accounted(t, got)
		if got.Read >= got.Total || !strings.HasSuffix(got.Text, " 40") {
			t.Errorf("read %d of %d", got.Read, got.Total)
		}
	})

	t.Run("shown are the errors, or else the end", func(t *testing.T) {
		got := Trim("make", long+"error: one\n"+long+"error: two\n", true, trimGap)
		if strings.Join(got.Shown, "|") != "error: one|error: two" {
			t.Errorf("shown %q", got.Shown)
		}
		got = Trim("make", long, false, trimGap)
		if strings.Join(got.Shown, "|") != "line 398 of the output|line 399 of the output|line 400 of the output" {
			t.Errorf("shown %q", got.Shown)
		}
	})
}
