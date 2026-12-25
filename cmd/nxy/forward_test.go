package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestForwardHelper is the child process of TestForwardToNewerInstalled: the test binary, copied as a newer nxy.
func TestForwardHelper(t *testing.T) {
	if os.Getenv("NXY_TEST_FORWARD_CHILD") != "1" {
		t.Skip("helper")
	}
	in, _ := io.ReadAll(os.Stdin)
	exe, _ := os.Executable()
	os.Stdout.WriteString("child from=" + os.Getenv("NXY_FORWARDED_FROM") + " in=" + string(in) + "\n")
	os.Stdout.WriteString("exe=" + filepath.Join(filepath.Base(filepath.Dir(exe)), filepath.Base(exe)) + "\n")
	os.Exit(7)
}

func TestForwardToNewerInstalled(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	user := t.TempDir()
	bin := filepath.Join(user, "bin")
	cur := filepath.Join(bin, "1.0.0", "nxy"+ext)
	newer := filepath.Join(bin, "99.0.0", "nxy"+ext)
	for _, p := range []string{cur, newer} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NXY_TEST_FORWARD_CHILD", "1")
	args := []string{"-test.run=TestForwardHelper"}
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	run := func(exe string, e map[string]string) (int, bool, string) {
		var out, errb bytes.Buffer
		code, ok := forwardToNewer(exe, "1.0.0", ext == ".exe", env(e), args, strings.NewReader("hola"), &out, &errb)
		return code, ok, out.String()
	}

	code, ok, out := run(cur, nil)
	if !ok || code != 7 || !strings.Contains(out, "child from=1.0.0 in=hola") {
		t.Fatalf("no reenvió: code=%d ok=%v out=%q", code, ok, out)
	}
	if _, ok, _ := run(cur, map[string]string{"NXY_BIN": "x"}); ok {
		t.Error("reenvió con NXY_BIN")
	}
	if _, ok, _ := run(cur, map[string]string{"NXY_FORWARDED_FROM": "0.9.0"}); ok {
		t.Error("reenvió con NXY_FORWARDED_FROM")
	}
	if _, ok, _ := run(self, nil); ok {
		t.Error("reenvió desde fuera de ~/.nxy/bin")
	}
	if _, ok, _ := run(newer, nil); ok {
		t.Error("reenvió siendo la más nueva")
	}

	// A beta, even a higher one, is never forwarded to.
	beta := filepath.Join(bin, "99.1.0-beta.1", "nxy"+ext)
	os.MkdirAll(filepath.Dir(beta), 0o755)
	if err := os.WriteFile(beta, data, 0o755); err != nil {
		t.Fatal(err)
	}
	code, ok, out = run(cur, nil)
	if !ok || code != 7 || !strings.Contains(out, "exe="+filepath.Join("99.0.0", "nxy"+ext)+"\n") {
		t.Errorf("con una beta instalada no pasó a la 99.0.0: code=%d ok=%v out=%q", code, ok, out)
	}
	if err := os.RemoveAll(filepath.Dir(newer)); err != nil {
		t.Fatal(err)
	}
	if _, ok, out := run(cur, nil); ok {
		t.Errorf("reenvió a una beta: out=%q", out)
	}
}
