package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// forwardIfNewer: after an update Claude Code can keep loading the old plugin, whose shim runs the
// old binary. That binary hands the call to the newest one installed.
func forwardIfNewer(args []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	exe, err := os.Executable()
	if err != nil {
		return 0, false
	}
	return forwardToNewer(exe, version.Version, runtime.GOOS == "windows", os.Getenv, args, stdin, stdout, stderr)
}

// forwardToNewer runs the newest <userDir>/bin/<v>/nxy when exe lives in <userDir>/bin/<current>/
// and that one is newer, unless NXY_BIN or NXY_FORWARDED_FROM is set. It reports whether it ran.
func forwardToNewer(exe, current string, windows bool, getenv func(string) string, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	if getenv("NXY_BIN") != "" || getenv("NXY_FORWARDED_FROM") != "" {
		return 0, false
	}
	verDir := filepath.Dir(exe)
	binDir := filepath.Dir(verDir)
	if filepath.Base(binDir) != "bin" || version.Compare(filepath.Base(verDir), "0.0.0") < 0 {
		return 0, false
	}
	goos := "linux"
	if windows {
		goos = "windows"
	}
	v, path := update.Newest(binDir, goos)
	if v == "" || version.Compare(v, current) <= 0 || filepath.Clean(path) == filepath.Clean(exe) {
		return 0, false
	}
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	cmd.Env = append(os.Environ(), "NXY_FORWARDED_FROM="+current)
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), true
		}
		return 0, false // could not start it: this binary answers
	}
	return 0, true
}
