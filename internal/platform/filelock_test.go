package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// lockHolder starts the test binary in the "lockhold" role and waits until it
// holds the lock. The returned func kills it and waits for it to be gone.
func lockHolder(t *testing.T, path string, env ...string) (kill func()) {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), append([]string{
		"NXY_PT_ROLE=lockhold", "NXY_PT_LOCK=" + path, "NXY_PT_READY=" + ready}, env...)...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	kill = func() {
		if done {
			return
		}
		done = true
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	t.Cleanup(kill)
	waitFile(t, ready)
	return kill
}

func waitFile(t *testing.T, path string) []byte {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			return b
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never appeared", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// lockSoon retries while the system finishes releasing a dead owner's lock.
func lockSoon(t *testing.T, path string) *FileLock {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		l, err := TryLock(path)
		if err == nil {
			return l
		}
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			t.Fatalf("TryLock: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func mustBeLocked(t *testing.T, path string) {
	t.Helper()
	l, err := TryLock(path)
	if err == nil {
		l.Unlock()
		t.Fatal("TryLock took a lock that is held")
	}
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("TryLock = %v, want ErrLocked", err)
	}
}

func TestFileLock(t *testing.T) {
	t.Run("same process", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "s.lock")
		l, err := TryLock(path)
		if err != nil {
			t.Fatal(err)
		}
		mustBeLocked(t, path)
		if err := l.Unlock(); err != nil {
			t.Fatal(err)
		}
		again, err := TryLock(path)
		if err != nil {
			t.Fatalf("after Unlock: %v", err)
		}
		defer again.Unlock()
		// A second Unlock of the old lock does not release the new one.
		if err := l.Unlock(); err != nil {
			t.Fatalf("second Unlock: %v", err)
		}
		mustBeLocked(t, path)
	})

	t.Run("other process, then killed", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "s.lock")
		kill := lockHolder(t, path)
		mustBeLocked(t, path)
		kill()
		lockSoon(t, path).Unlock()
	})

	t.Run("a surviving child does not keep it", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "s.lock")
		pidFile := filepath.Join(t.TempDir(), "pid")
		kill := lockHolder(t, path, "NXY_PT_FILE="+pidFile)
		child, err := strconv.Atoi(string(waitFile(t, pidFile)))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if p, err := os.FindProcess(child); err == nil {
				_ = p.Kill()
			}
		}()
		kill()
		lockSoon(t, path).Unlock()
		if !pidAlive(child) {
			t.Fatal("the child died with its parent: the test proves nothing")
		}
	})
}
