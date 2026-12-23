package main

import (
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
	choose("comando", "1\r") // what a yes in this chat covers
	w.expect("fin1:si")

	w.send("pregunta\r")
	choose("azul", "2\r")
	w.expect("elegido:azul")

	w.send("largo\r")
	w.expect("trabajando")
	w.send("encolado\r")
	w.expect("encolado")
	w.send("\x1b")
	w.expect("Frenado.")
	w.send("\r") // what was queued is back in the box
	w.expect("eco:encolado")

	w.send("/modelo otro/dos\r")
	w.expect("otro")

	w.send("limite\r")
	w.expect("Límite")
	w.send("\x15") // the message is back in the box
	w.send("sigue\r")
	w.expect("eco:sigue")
	w.quit()
	id := w.howToResume()

	w.start("--continue")
	w.expect("eco:sigue")
	w.expect("otro") // with the model it was left with
	w.send("vuelvo\r")
	w.expect("eco:vuelvo")
	w.quit()
	if got := w.howToResume(); got != id {
		t.Fatalf("resume %s, want %s", got, id)
	}
	if n := w.saved(); n != 1 {
		t.Fatalf("%d sessions saved", n)
	}
}
