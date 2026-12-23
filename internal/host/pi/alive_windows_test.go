//go:build windows

package pi

import (
	"errors"
	"os/exec"
	"syscall"
)

func pidAlive(pid int) bool {
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == 259
}

// freeze always fails: Windows has no SIGSTOP.
func freeze(int) error { return errors.New("no SIGSTOP on Windows") }

// ownGroup does nothing: the job holds every descendant.
func ownGroup(*exec.Cmd) {}
