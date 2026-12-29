package tools

import (
	"testing"
	"time"
)

func TestRtkPipe(t *testing.T) {
	stub := buildStub(t)

	got, ok := RtkPipe(stub, "go-test", "ok  uno\n--- FAIL: TestDos\nok  tres\n")
	if !ok || got != "stub go-test\n--- FAIL: TestDos" {
		t.Errorf("got %q, %v", got, ok)
	}

	// a failure is like not having it
	for name, bin := range map[string]string{"unknown": stub, "none": stub, "go-test": stub + "-is-not-there"} {
		if got, ok := RtkPipe(bin, name, "FAIL\n"); ok {
			t.Errorf("%s of %s: %q", name, bin, got)
		}
	}

	old := pipeTimeout
	pipeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { pipeTimeout = old })
	start := time.Now()
	if got, ok := RtkPipe(stub, "sleep", "FAIL\n"); ok || time.Since(start) > 5*time.Second {
		t.Errorf("after %v: %q, %v", time.Since(start), got, ok)
	}
}
