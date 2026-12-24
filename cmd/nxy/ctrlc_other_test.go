//go:build !windows

package main

// enableCtrlC is only needed on Windows.
func enableCtrlC() {}
