//go:build !windows

package platform

import (
	"os/exec"
	"syscall"
)

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// ownGroup makes c lead a group of its own, as Pi does with its commands.
func ownGroup(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
