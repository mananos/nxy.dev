package main

import (
	"strings"
	"testing"
	"time"
)

// TestShellFlow is a whole conversation, by keyboard, from opening the shell to
// going on with it the next time.
func TestShellFlow(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
	// choose answers a question once it takes keys
	choose := func(shown, key string) {
		t.Helper()
		w.expect(shown)
		time.Sleep(time.Second)
		w.send(key)
	}
	w.open()
	w.send("hola\r")
	w.expect("eco:hola")

	w.send("corre:uno\r")
	choose("comando", "\r") // what a yes in this chat covers; the yes of once is marked
	w.expect("fin1:si")

	w.send("pregunta\r")
	choose("azul", "\x1b[B\r")
	w.expect("elegido:azul")

	w.send("largo\r")
	w.expect("trabajando")
	w.send("encolado\r")
	w.expect("encolado")
	w.send("\x1b")
	w.expect("Frenado.")
	w.send("\r") // what was queued is back in the box
	w.expect("eco:encolado")

	w.send("/model otro/dos\r")
	w.expect("otro")

	w.send("limite\r")
	w.expect("Límite")
	w.send("\x15") // the message is back in the box
	w.send("sigue\r")
	w.expect("eco:sigue")
	w.quit()
	id := w.howToResume()

	w.start("--continue")
	w.expect("otro") // with the model it was left with, which the panel says first
	w.expect("eco:sigue")
	w.send("vuelvo\r")
	w.expect("eco:vuelvo")
	w.quit()
	if got := w.howToResume(); got != id {
		t.Fatalf("resume %s, want %s", got, id)
	}
	if n := w.saved(); n != 1 {
		t.Fatalf("%d sessions saved", n)
	}

	// a model that is not there is named once, and it is the one asked for
	w.start("--continue", "--model", "falso/ninguno")
	// The hint of the shell may show until the notice of the engine comes, and
	// goes away with it: only what is drawn from the notice on counts.
	const notice = "pedido"
	w.expect("¿Con cuál seguimos?")
	time.Sleep(time.Second)
	// the window of the list may cover the notice before it is ever drawn: it is
	// read once that is closed
	w.send("\x1b")
	w.expect(notice)
	time.Sleep(time.Second)
	got := w.s.Output()
	if after := got[strings.LastIndex(got, notice):]; strings.Contains(after, "disponible") {
		t.Fatalf("said twice:\n%s", got)
	}
	w.quit()
}
