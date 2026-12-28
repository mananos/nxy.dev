package main

import (
	"strings"
	"testing"
)

// TestShellRead is reading a chat in the shell, on the screen: the code of an
// answer, the steps that stay in sight, opening what is long and what was
// thought, searching, trying again, leaving a message for later, summing up and
// the title of the window.
func TestShellRead(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
	w.open()
	hidden := func(what string, texts ...string) {
		t.Helper()
		w.shows(what, func(screen string) bool {
			for _, text := range texts {
				if strings.Contains(screen, text) {
					return false
				}
			}
			return true
		})
	}

	// code, and a step whose last lines stay in sight once the turn ended
	w.send("lee\r")
	w.showing("func codigo", "fila08", "fila10", "Ctrl+O", "Ctrl+T")
	hidden("the first lines folded", "fila01", "razono en secreto")

	w.send("\x0f") // Ctrl+O
	w.showing("fila01", "fila10")
	w.send("\x0f")
	hidden("folded again", "fila01")

	w.send("\x14") // Ctrl+T
	w.showing("razono en secreto")
	w.send("\x14")
	hidden("the thought folded", "razono en secreto")

	w.send("\x06") // Ctrl+F finds what is folded, and opens it
	w.send("fila02")
	w.showing("fila02", "1 de 1")
	w.send("\x1b")
	hidden("the search closed", "1 de 1")

	// a turn that fails is tried again with a key
	w.send("falla\r")
	w.showing("fallo falso")
	w.send("\x12") // Ctrl+R
	w.showing("eco:falla")

	// Ctrl+Q leaves it for the end of the turn, Enter says it now
	w.send("largo\r")
	w.showing("trabajando")
	w.send("despues\x11") // Ctrl+Q
	w.showing("│ despues")
	w.send("termina\r")
	w.showing("eco:termina", "eco:despues", "Terminó") // a chat at work is not summed up

	w.send("/compact\r")
	w.showing("Se resumió la charla", "eco:despues")

	// the title of the window says how it goes
	for _, title := range []string{"trabajando · ", "terminó · "} {
		w.shows("the title "+title, func(string) bool { return strings.Contains(w.s.Raw(), "\x1b]0;"+title) })
	}
	w.quit()
}
