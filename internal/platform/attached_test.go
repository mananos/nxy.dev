package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRunAttached(t *testing.T) {
	ctx := context.Background()

	t.Run("exit code, environment and folder", func(t *testing.T) {
		dir := t.TempDir()
		code, interrupted, err := RunAttached(ctx, TreeSpec{
			Dir:  dir,
			Argv: []string{os.Args[0]},
			Env:  []string{"NXY_PT_ROLE=attached", "NXY_PT_VALUE=hola"},
		})
		if err != nil || interrupted || code != 7 {
			t.Fatalf("RunAttached = %d, %v, %v; want 7, false, nil", code, interrupted, err)
		}
		// The program writes in its own folder what it got.
		got, err := os.ReadFile(filepath.Join(dir, "got"))
		if err != nil || string(got) != "hola" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("missing program", func(t *testing.T) {
		code, _, err := RunAttached(ctx, TreeSpec{Argv: []string{"nxy-no-such-program"}})
		if !errors.Is(err, exec.ErrNotFound) || code != -1 {
			t.Fatalf("RunAttached = %d, %v; want -1, exec.ErrNotFound", code, err)
		}
	})

	t.Run("empty argv", func(t *testing.T) {
		if code, _, err := RunAttached(ctx, TreeSpec{}); err == nil || code != -1 {
			t.Fatalf("RunAttached = %d, %v; want -1 and an error", code, err)
		}
	})

	t.Run("cut by the context", func(t *testing.T) {
		short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		start := time.Now()
		code, _, err := RunAttached(short, TreeSpec{Argv: []string{os.Args[0]}, Env: []string{"NXY_PT_ROLE=sleep"}})
		if !errors.Is(err, context.DeadlineExceeded) || code != -1 {
			t.Fatalf("RunAttached = %d, %v; want -1, deadline exceeded", code, err)
		}
		if d := time.Since(start); d > time.Minute {
			t.Fatalf("took %v", d)
		}
	})
}
