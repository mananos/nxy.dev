//go:build !windows

package platform

import (
	"os/exec"
	"syscall"
)

type procTree struct{ pgid int }

// treePrepare puts the child in its own process group.
func treePrepare(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func treeAttach(c *exec.Cmd) (*procTree, error) { return &procTree{pgid: c.Process.Pid}, nil }

// kill sends SIGKILL to the whole group.
func (t *procTree) kill() error {
	if err := syscall.Kill(-t.pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		return err
	}
	return nil
}

func (t *procTree) close() {}
