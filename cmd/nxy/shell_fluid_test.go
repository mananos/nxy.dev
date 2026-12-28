package main

import (
	"strings"
	"testing"
	"time"
)

// TestShellFluid is writing in the shell, reading the screen: the list of
// commands, the files of an @, a new line with Shift+Enter, a big paste, a no
// with its reason and, after closing, what was sent before.
func TestShellFluid(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
	mustWrite(t, "notas.txt", "")
	mustWrite(t, ".env", "CLAVE=1")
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

	// the list of commands gets smaller with each letter, and Esc closes it
	w.send("/")
	w.showing("Comandos", "/model", "/sessions", "Tab completar")
	w.send("mdl") // "mod" is also the start of /mode
	w.showing("/model", "1 de ")
	w.send("\x1b")
	hidden("the list closed", "Tab completar")
	w.send("\x03") // erases what was written, and does not leave
	hidden("the box erased", "/mdl")

	// @ names a file of the project, never one with secrets
	w.send("mira @")
	w.showing("Archivos", "notas.txt")
	if screen := w.s.Shown(); strings.Contains(screen, ".env") {
		t.Fatalf("a file with secrets is offered:\n%s", screen)
	}
	w.send("not")
	w.showing("Archivos", "1 de 1", "notas.txt")
	w.send("\r")
	hidden("the list closed", "Tab completar")
	w.showing("mira notas.txt")
	w.send("\r")
	w.showing("eco:mira notas.txt")

	// Shift+Enter is a new line, not a send
	w.send("uno\x1b[13;2u")
	w.send("dos")
	w.showing("uno", "dos")
	if screen := w.s.Shown(); strings.Contains(screen, "eco:uno") {
		t.Fatalf("Shift+Enter sent it:\n%s", screen)
	}
	w.send("\r")
	w.showing("eco:uno|dos")

	// a big paste is summed up in the box and sent whole
	lines := make([]string, 15)
	for i := range lines {
		lines[i] = "pega" + string(rune('a'+i))
	}
	w.send("\x1b[200~" + strings.Join(lines, "\r") + "\x1b[201~")
	w.showing("[pegado: 15 renglones]")
	w.send("\r")
	w.showing("eco:pegaa|pegab", "pegao")

	// a no to a permission, saying why
	w.send("corre:uno\r")
	w.showing("Te pide permiso")
	time.Sleep(time.Second) // a new question takes no keys for a while
	w.send("\x1b[B\x1b[B\x1b[B\r")
	w.showing("contestar")
	w.send("peligroso\r")
	w.expect("fin1:no:" + denied + "peligroso")
	w.quit()

	// after closing, what was sent is still there
	w.open()
	hidden("a new chat", "corre:uno")
	time.Sleep(time.Second) // the messages sent before are read apart
	w.send("\x1b[A")
	w.showing("corre:uno")
	w.send("\x03")
	hidden("the box erased", "corre:uno")
	w.quit()
}
