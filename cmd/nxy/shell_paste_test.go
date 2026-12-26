package main

import "testing"

// TestPaste: on a simulated terminal, what the terminal pastes comes clean and
// is not sent, and through ssh Ctrl+V says how to paste, without reading the
// clipboard of this machine.
func TestPaste(t *testing.T) {
	w := newShellWorld(t)
	t.Setenv("SSH_CONNECTION", "10.0.0.1 1 10.0.0.2 22")
	mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
	w.open()
	w.send("\x16")
	w.showing("por SSH")
	w.send("\x1b[200~alfa\r\x1b[31mbeta\x1b[0m\x1b[201~")
	w.showing("alfa", "beta")
	w.send("\r")
	w.showing("eco:alfa|beta")
	w.quit()
}
