package pi

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// A rg.exe that comes with the project must not run when Pi looks for rg.
func TestProgramOfTheFolderDoesNotRun(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows looks in the current folder before PATH")
	}
	// the shell of who runs the tests may define it, and that would hide all
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	if err := os.Unsetenv("NoDefaultCurrentDirectoryInExePath"); err != nil {
		t.Fatal(err)
	}
	self, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	plant := func(dir string) (mark string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "rg.exe"), self, 0o755); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(dir, plantedMark)
	}

	// without the protection it does run: the test can tell
	control := t.TempDir()
	mark := plant(control)
	cmd := exec.Command("cmd", "/c", "rg", "--version")
	cmd.Dir = control
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("control: %v: %s", err, out)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatalf("control: the planted rg.exe did not run: %v", err)
	}

	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "fake.jsonl")
	mark = plant(dir)
	s, err := Open(Options{Dir: dir, argv: []string{os.Args[0]},
		Env: []string{fakeVar + "=1", fakeLogVar + "=" + log, fakeProbeVar + "=1"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	c := &client{t: t, s: s, log: log}
	for deadline := time.Now().Add(testWait); !slices.ContainsFunc(c.received(),
		func(e fakeEntry) bool { return e.Type == probed }); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the fake did not probe")
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the rg.exe of the folder ran")
	}
}
