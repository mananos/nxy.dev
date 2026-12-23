//go:build !windows

package pi

import (
	"os/exec"
	"syscall"
)

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// freeze stops pid where it is, without ending it.
func freeze(pid int) error { return syscall.Kill(pid, syscall.SIGSTOP) }

// ownGroup makes c lead a group of its own, as Pi does with its commands.
func ownGroup(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
