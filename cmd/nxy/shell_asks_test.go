package main

import (
	"strings"
	"testing"
	"time"
)

// TestShellAsks is a chat where the model asks with options, keeps a list of
// tasks and repeats a step, and the person changes what waits and is asked
// about a command that deletes: with room for the panel and in a small window.
func TestShellAsks(t *testing.T) {
	for _, size := range []struct {
		name       string
		cols, rows int
		panel      bool
	}{
		{"big", 150, 44, true},
		{"small", 80, 24, false},
	} {
		t.Run(size.name, func(t *testing.T) { shellAsks(t, size.cols, size.rows, size.panel) })
	}
}

func shellAsks(t *testing.T, cols, rows int, panel bool) {
	const up, esc, ctrlQ = "\x1b[A", "\x1b", "\x11"
	w := newShellWorld(t)
	mustWrite(t, "viejo.txt", "algo")
	// nothing is asked for permission but what destroys and what repeats
	w.start("--mode", "yolo")
	w.resize(cols, rows)
	w.showing("Uno")
	// answerable waits for the question, which does not take keys at once
	answerable := func(texts ...string) {
		t.Helper()
		w.showing(texts...)
		time.Sleep(time.Second)
	}
	lacks := func(texts ...string) {
		t.Helper()
		screen := w.s.Shown()
		for _, text := range texts {
			if strings.Contains(screen, text) {
				t.Fatalf("%q is on the screen:\n%s", text, screen)
			}
		}
	}

	// a question with options, answered in the person's own words
	w.send("decidir\r")
	answerable("Te pregunta", "¿Qué base usamos?", "SQLite", "Un archivo solo", "Postgres", "Contestar con mis palabras")
	w.send(down + down + "\r")
	w.showing("Escribí tu respuesta")
	w.send("una propia")
	w.showing("una propia")
	w.send("\r")
	w.showing("dicho:La persona contestó con sus palabras: una propia")
	lacks("nxy_ask")

	// the list of tasks, with the turn going on
	w.send("tareas\r")
	w.showing("anotado")
	if panel {
		w.showing("Tareas", "1 de 3", "● escribir la prueba", "○ correr el CI")
	} else {
		w.showing("escribir la prueba  2 de 3")
		lacks("Tareas", "correr el CI")
	}
	lacks("nxy_tasks")

	// the last message that waits is brought back, and Esc leaves it as it was
	w.send("primero\r")
	w.showing("│ primero")
	w.send("segundo\r")
	w.showing("│ segundo")
	w.send("tercero" + ctrlQ)
	w.showing("│ tercero", "Van ahora", "Esperan a que termine")
	w.send(up)
	w.showing("│  tercero", "modificando este")
	w.send(" cambiado")
	w.showing("tercero cambiado")
	w.send(esc)
	w.shows("the queue as it was", func(screen string) bool {
		return !strings.Contains(screen, "cambiado") && !strings.Contains(screen, "modificando este") &&
			strings.Contains(screen, "│ primero") && strings.Contains(screen, "│ segundo") && strings.Contains(screen, "│ tercero")
	})
	w.send("termina\r")
	w.resize(150, 44) // where the four answers fit
	w.shows("all of it, in its order", func(screen string) bool {
		last := -1
		for _, said := range []string{"eco:primero", "eco:segundo", "eco:termina", "eco:tercero"} {
			at := strings.Index(screen, said)
			if at <= last {
				return false
			}
			last = at
		}
		return true
	})
	w.resize(cols, rows)

	// a command that deletes is asked about, with no for the chat and marked no
	w.send("corre:rm viejo.txt\r")
	answerable("Te pide permiso", "Este comando borra archivos", "rm viejo.txt", "› No", "Sí, esta vez")
	lacks("siempre")
	w.send("\r")
	w.showing("fin1:no:La persona no dio permiso")

	// a step that repeats
	w.send("repite\r")
	answerable("Se trabó", "Corrió 3 veces lo mismo y falló igual", "go test ./carrito",
		"Decirle qué probar", "Que siga intentando", "Dejarlo acá")
	w.send("\r")
	w.showing("Escribí qué querés que pruebe")
	w.send("mirar el registro")
	w.showing("mirar el registro")
	w.send("\r")
	w.showing("probar:mirar el registro")
	w.quit()
}
