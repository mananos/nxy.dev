//go:build windows

package platform

import (
	"os/exec"
	"runtime"
	"syscall"

	"golang.org/x/sys/windows"
)

func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// openPath asks ShellExecute, which says if it failed.
func openPath(path string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	// COM is of the thread, and some associations take it
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE, 1, is that it was already started: it is left as often too
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || err == syscall.Errno(1) {
		defer windows.CoUninitialize()
	}
	return openAsking(path, system, shellExecute)
}

func shellExecute(verb, file, args string) error {
	var wide [3]*uint16
	for i, s := range []string{verb, file, args} {
		if s == "" {
			continue // none
		}
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			return err
		}
		wide[i] = p
	}
	return windows.ShellExecute(0, wide[0], wide[1], wide[2], nil, windows.SW_SHOWNORMAL)
}
