//go:build windows

package main

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestTuiSplitWtCommandLine(t *testing.T) {
	shim := `C:\Users\A B\.nxy\bin\nxy.cmd`
	argv := splitArgv("windows", func(k string) string {
		if k == "WT_SESSION" {
			return "x"
		}
		return ""
	}, splitLauncher("windows", shim), `C:\my proj;x`)
	if argv == nil {
		t.Fatal("no argv")
	}
	line := windows.ComposeCommandLine(argv[1:])
	back, err := windows.DecomposeCommandLine(line)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(back, "\x00") != strings.Join(argv[1:], "\x00") {
		t.Errorf("round trip: got %q, want %q (line %s)", back, argv[1:], line)
	}
}
