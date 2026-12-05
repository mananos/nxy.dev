package tools

import (
	"os"
	"testing"
	"time"
)

func TestFindD2StatusSlow(t *testing.T) {
	_, getenv := isolate(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NXY_FAKE_D2", "sleep")
	old := versionTimeout
	versionTimeout = 300 * time.Millisecond
	defer func() { versionTimeout = old }()
	g := withEnv(getenv, map[string]string{"NXY_D2_PATH": self, "ProgramFiles": t.TempDir()})
	p, _, st := FindD2Status(g)
	if st != D2Slow || p != self {
		t.Fatalf("got %q %v, want slow with the candidate", p, st)
	}
	if _, _, ok := FindD2(g); ok {
		t.Error("FindD2 must not report a slow d2 as found")
	}
}

func TestFindD2StatusMissing(t *testing.T) {
	_, getenv := isolate(t)
	g := withEnv(getenv, map[string]string{"NXY_D2_PATH": "/no/such/d2", "ProgramFiles": t.TempDir()})
	if p, _, st := FindD2Status(g); st != D2Missing || p != "" {
		t.Fatalf("got %q %v, want missing", p, st)
	}
}
