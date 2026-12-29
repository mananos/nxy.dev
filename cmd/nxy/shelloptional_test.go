package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// optionalTools puts the version of each program that is optional on the machine
// of a test; one without a version is not there.
func optionalTools(t *testing.T, rtk, rg, graph string) {
	t.Helper()
	oldRtk, oldRg, oldGraph := lookRtk, lookRg, lookCodegraph
	t.Cleanup(func() { lookRtk, lookRg, lookCodegraph = oldRtk, oldRg, oldGraph })
	as := func(v string) func() (string, bool) { return func() (string, bool) { return v, v != "" } }
	lookRtk, lookRg, lookCodegraph = as(rtk), as(rg), as(graph)
}

func TestDoctorOptional(t *testing.T) {
	var copied string
	old := copyOut
	copyOut = func(text string, _ io.StringWriter) error { copied = text; return nil }
	t.Cleanup(func() { copyOut = old })
	names := []string{"rtk", "ripgrep", "codegraph"}

	t.Run("without them it says how to add each, with no warning", func(t *testing.T) {
		doctorWorld(t)
		optionalTools(t, "", "", "")
		code, out, errs := runCmd(t, "", "doctor", "--copy")
		if code != 0 {
			t.Fatalf("exit %d, %q %q", code, out, errs)
		}
		for _, text := range []string{out, copied} {
			for _, name := range names {
				says(t, text, "·", name, "falta")
			}
			if !strings.Contains(text, "Todo en orden.") || strings.Count(text, "Sumarlo: ") != 3 || strings.Contains(text, "Arreglo") {
				t.Errorf("%s", text)
			}
		}
	})

	t.Run("with them it says their versions", func(t *testing.T) {
		doctorWorld(t)
		optionalTools(t, "1.3.0", "16.0.0", "0.9.1")
		dir := t.TempDir()
		mustWrite(t, filepath.Join(dir, ".codegraph", "codegraph.db"), "")
		t.Chdir(dir)
		t.Setenv("CODEGRAPH_DIR", "")
		_, out, _ := runCmd(t, "", "doctor")
		says(t, out, "✓", "rtk", "1.3.0")
		says(t, out, "✓", "ripgrep", "16.0.0")
		says(t, out, "✓", "codegraph", "0.9.1")
		if strings.Contains(out, "Sumarlo") || strings.Contains(out, "codegraph init") {
			t.Errorf("%s", out)
		}
	})

	t.Run("codegraph without an index", func(t *testing.T) {
		doctorWorld(t)
		optionalTools(t, "1.3.0", "16.0.0", "0.9.1")
		t.Chdir(t.TempDir())
		t.Setenv("CODEGRAPH_DIR", "")
		_, out, _ := runCmd(t, "", "doctor", "--copy")
		says(t, out, "·", "codegraph", "0.9.1")
		for _, text := range []string{out, copied} {
			if !strings.Contains(text, "Sumarlo: codegraph init") || !strings.Contains(text, "Todo en orden.") {
				t.Errorf("%s", text)
			}
		}
	})

	t.Run("in English", func(t *testing.T) {
		w, _ := doctorWorld(t)
		optionalTools(t, "", "", "")
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"lang":"en"}}`)
		_, out, _ := runCmd(t, "", "doctor")
		says(t, out, "·", "ripgrep", "missing")
		if strings.Count(out, "Add it: ") != 3 || !strings.Contains(out, "All good.") {
			t.Errorf("%s", out)
		}
	})

	t.Run("opening the shell does not name them", func(t *testing.T) {
		doctorWorld(t)
		optionalTools(t, "", "", "")
		for _, args := range [][]string{{"shell", "--check"}, {"shell"}} {
			_, out, errs := runCmd(t, "hola", args...)
			for _, name := range names {
				if strings.Contains(strings.ToLower(out+errs), name) {
					t.Errorf("%v names %s: %q %q", args, name, out, errs)
				}
			}
		}
	})
}

func TestCondenseShell(t *testing.T) {
	// built before the world, which leaves the module
	stub := filepath.Join(t.TempDir(), "rtk")
	if runtime.GOOS == "windows" {
		stub += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", stub, "github.com/mananos/nxy.dev/v2/internal/goldentest/rtkstub").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	w := newShellWorld(t)
	t.Setenv("NXY_RTK_PATH", stub)
	for _, name := range []string{"NXY_FILTER", "NXY_ENGINE"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	dir := t.TempDir()
	for config, want := range map[string]bool{
		`{}`:                           true,
		`{"filter":{"engine":"rtk"}}`:  true,
		`{"filter":{"engine":"off"}}`:  false,
		`{"modules":{"filter":false}}`: false,
	} {
		mustWrite(t, filepath.Join(w.home, "config.json"), config)
		got, ok := shellCondense(dir)("go-test", "--- FAIL: TestUno\n")
		if ok != want || want && got != "stub go-test\n--- FAIL: TestUno" {
			t.Errorf("%s: %q, %v", config, got, ok)
		}
	}
}
