package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// RunAttached runs spec.Argv in the foreground with the terminal of nxy, and
// waits for it; spec.Stdin and spec.Keep are ignored. It has no process tree of
// its own: Ctrl+C reaches it, and what it leaves running (a browser) stays. While
// it runs, Ctrl+C does not end nxy; interrupted tells whether there was one. A
// non-zero exit is not an error: err is for a process that cannot start or an
// expired ctx, which kills it, and then exit is -1.
func RunAttached(ctx context.Context, spec TreeSpec) (exit int, interrupted bool, err error) {
	if len(spec.Argv) == 0 {
		return -1, false, errors.New("runattached: empty argv")
	}
	c := exec.CommandContext(ctx, spec.Argv[0], spec.Argv[1:]...)
	c.Dir = spec.Dir
	if len(spec.Env) > 0 {
		c.Env = append(c.Environ(), spec.Env...)
	}
	return attached(ctx, c)
}

// RunScript runs the script at path with args like RunAttached: a batch file on
// Windows, a script of sh elsewhere.
func RunScript(ctx context.Context, path string, args []string) (exit int, interrupted bool, err error) {
	return attached(ctx, scriptCmd(ctx, path, args))
}

func attached(ctx context.Context, c *exec.Cmd) (exit int, interrupted bool, err error) {
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr

	// Notify and not Ignore: an ignored signal stays ignored in the child.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	runErr := c.Run()
	signal.Stop(signals) // nothing else is delivered once it returns
	interrupted = len(signals) > 0

	if ctx.Err() != nil {
		return -1, interrupted, ctx.Err()
	}
	var ee *exec.ExitError
	if runErr != nil && !errors.As(runErr, &ee) {
		return -1, interrupted, runErr
	}
	return c.ProcessState.ExitCode(), interrupted, nil
}
