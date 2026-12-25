package main

import "testing"

// The line nxy update says is the one of docs/shell.md, which TestShellInstall
// pastes (internal/programtest/install).
func TestInstallLineOfDocs(t *testing.T) {
	d := installLines(t)
	if d.PS != installLine("windows") || d.SH != installLine("linux") {
		t.Fatalf("docs/shell.md: the lines that install are %+v, and nxy update says %q and %q", d, installLine("windows"), installLine("linux"))
	}
}
