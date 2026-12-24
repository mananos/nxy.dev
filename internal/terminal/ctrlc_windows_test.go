package terminal

import "golang.org/x/sys/windows"

// enableCtrlC undoes the "ignore Ctrl+C" that a process inherits when an
// ancestor was started in a process group of its own, as test runners do.
func enableCtrlC() {
	_, _, _ = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler").Call(0, 0)
}
