package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// TreeSpec describes a process run by RunTree or StartTree. StartTree ignores
// Stdin and Keep: it hands out the pipes instead.
type TreeSpec struct {
	Dir   string
	Argv  []string
	Env   []string // added to the inherited environment
	Stdin string
	Keep  int // bytes kept from the tail of stdout (stderr keeps 4096)
}

// TreeResult is what a RunTree process left behind.
type TreeResult struct {
	Exit           int
	Stdout, Stderr string
}

// RunTree runs argv directly with stdout apart from stderr, inside a process tree
// (job object on Windows, process group elsewhere) that is killed when ctx ends
// and swept once the process exits, so no descendant outlives the call. On Windows
// the job also dies with nxy itself. A non-zero exit is not an error: err is for a
// process that cannot start or an expired ctx.
func RunTree(ctx context.Context, spec TreeSpec) (TreeResult, error) {
	if len(spec.Argv) == 0 {
		return TreeResult{Exit: -1}, errors.New("runtree: empty argv")
	}
	c := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	c.Dir = spec.Dir
	if len(spec.Env) > 0 {
		c.Env = append(os.Environ(), spec.Env...)
	}
	if spec.Stdin != "" {
		c.Stdin = strings.NewReader(spec.Stdin)
	}
	o, e := &tailWriter{keep: spec.Keep}, &tailWriter{keep: 4096}
	c.Stdout, c.Stderr = o, e
	c.WaitDelay = 3 * time.Second
	treePrepare(c)
	if err := c.Start(); err != nil {
		return TreeResult{Exit: -1}, err
	}
	tree, err := treeAttach(c, "")
	if err != nil {
		_ = c.Process.Kill()
		_ = c.Wait()
		return TreeResult{Exit: -1}, err
	}
	defer tree.close()

	done := make(chan struct{})
	killed := make(chan struct{})
	go func() {
		defer close(killed)
		select {
		case <-ctx.Done():
			_ = tree.kill()
		case <-done:
		}
	}()
	runErr := c.Wait()
	close(done)
	<-killed
	_ = tree.kill() // final sweep, always
	res := TreeResult{Stdout: o.String(), Stderr: e.String()}
	if ctx.Err() != nil {
		res.Exit = -1
		return res, ctx.Err()
	}
	var ee *exec.ExitError
	switch {
	case runErr == nil, errors.Is(runErr, exec.ErrWaitDelay) && c.ProcessState != nil:
		res.Exit = c.ProcessState.ExitCode()
		return res, nil
	case errors.As(runErr, &ee):
		res.Exit = ee.ExitCode()
		return res, nil
	}
	res.Exit = -1
	return res, runErr
}
