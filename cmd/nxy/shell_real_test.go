package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestShellRealPi is the shell with the installed Pi and the provider of the
// tests of internal/host/pi: it needs no account and calls no model. It only
// runs on request: NXY_PI_TREE=1.
func TestShellRealPi(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	provider, err := os.ReadFile(filepath.Join("..", "..", "internal", "host", "pi", "testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	// Pi loads the extensions of its folder by itself
	agent := t.TempDir()
	mustWrite(t, filepath.Join(agent, "extensions", "provider.ts"), string(provider))
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Setenv("PI_OFFLINE", "1")
	w := &shellWorld{t: t, home: t.TempDir()}
	t.Setenv("NXY_HOME", w.home)
	dir := t.TempDir()
	t.Chdir(dir)
	trustHere(t, w.home)

	// write asks the provider for a write and answers the permission it takes
	write := func(file, key string) {
		t.Helper()
		w.send(`write {"path":"` + file + `","content":"hecho"}` + "\r")
		w.expect("ediciones") // what a yes in this chat covers
		time.Sleep(time.Second)
		w.send(key)
	}
	quit := func() {
		t.Helper()
		w.send("\x03")
		w.expect("otra")
		w.send("\x03")
		if code, err := w.s.Wait(shellWait); err != nil || code != 0 {
			t.Fatalf("exit %d, %v\n%s", code, err, w.s.Output())
		}
	}

	w.start("--model", "prueba/prueba")
	w.answer("¿Instalo la búsqueda en la web?", "\r") // «Ahora no»: it is not offered again below
	w.expect("Prueba")
	write("negada.txt", "\x1b[B\x1b[B\x1b[B\r")
	w.expect("contestar")
	w.send("ZAFIRO\r")
	w.expect("no lo permitiste")
	w.expect("resultado:")
	if _, err := os.Stat(filepath.Join(dir, "negada.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the tool ran: %v", err)
	}
	write("marca.txt", "\r")
	w.expect("resultado:")
	if b, err := os.ReadFile(filepath.Join(dir, "marca.txt")); err != nil || string(b) != "hecho" {
		t.Fatalf("the tool did not run: %q, %v", b, err)
	}
	quit()
	id := w.howToResume()

	w.start("--continue")
	w.expect("resultado:")
	write("otra.txt", "\r") // resumed, it asks again
	w.expect("resultado:")
	quit()
	if got := w.howToResume(); got != id {
		t.Fatalf("resume %s, want %s", got, id)
	}

	// an image reaches Pi, and the chat resumed shows it
	writePNG(t, filepath.Join(dir, "foto.png"), 40, 20)
	w.start("--model", "prueba/ojos")
	w.expect("Ojos")
	w.send("@foto")
	w.showing("foto.png")
	time.Sleep(time.Second) // the list is read apart
	w.send("\r")
	w.showing("[imagen 1]  40 x 20  foto.png")
	w.send("\r")
	w.showing("imágenes: image/png 40.")
	quit()
	id = w.howToResume()

	w.start("--resume", id)
	w.showing("imágenes: image/png 40.", "[imagen 1]  40 x 20  foto.png")
	quit()
}
