package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// writePNG leaves a picture of that size in path and returns its bytes.
func writePNG(t *testing.T, path string, width, height int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, b.String())
	return b.Bytes()
}

// dragged is a file dragged to a terminal that marks what it pastes.
func dragged(path string) string { return "\x1b[200~\"" + path + "\"\x1b[201~" }

// TestShellImages is the whole way of an image on a simulated terminal: added
// with @ and dragged, one taken out, written between two, sent, and seen again
// on resuming; a model that does not see them says so. And a dragged path that
// comes as keys.
func TestShellImages(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	first := writePNG(t, filepath.Join(dir, "otra.png"), 30, 10)
	second := writePNG(t, filepath.Join(outside, "foto grande.png"), 40, 20)
	spaced := filepath.Join(outside, "foto grande.png")
	const (
		one = "[imagen 1]  30 x 10  otra.png"
		two = "[imagen 2]  40 x 20  foto grande.png"
	)
	gone := func(what, text string) {
		t.Helper()
		w.shows(what, func(screen string) bool { return !strings.Contains(screen, text) })
	}
	mention := func() {
		t.Helper()
		w.send("@otra")
		w.showing("otra.png")
		time.Sleep(500 * time.Millisecond) // the list is read apart
		w.send("\r")
	}

	w.open()
	w.send("ver ")
	mention()
	w.showing(one)
	w.send("y ") // the mention left a space after the tag
	w.send(dragged(spaced))
	w.showing("ver [imagen 1] y [imagen 2]", two)
	w.send("\x7f") // Backspace takes out the image and its row
	gone("the second taken out", "foto grande.png")
	w.send(dragged(spaced))
	w.showing(two)
	w.send("\x1b[D") // back over the tag, to write between the two
	w.send("con ")
	w.showing("ver [imagen 1] y con [imagen 2]")
	w.send("\r")
	// what reached Pi, in order, and what the chat says of each one
	w.showing("eco:ver [imagen 1] y con [imagen 2]", "llegaron 30x10 40x20", one, two)
	w.quit()
	id := w.howToResume()

	files, err := filepath.Glob(filepath.Join(w.home, "sessions", "*", id+".jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("saved: %v, %v", files, err)
	}
	saved, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{first, second} {
		if bytes.Contains(saved, []byte(base64.StdEncoding.EncodeToString(data))) {
			t.Error("the data of an image was saved")
		}
	}
	for _, name := range []string{"otra.png", "foto grande.png"} {
		if !bytes.Contains(saved, []byte(name)) {
			t.Errorf("%s was not saved", name)
		}
	}

	w.start("--resume", id)
	w.showing("ver [imagen 1] y con [imagen 2]", one, two)

	// a model that does not see them
	w.send("/model dos\r")
	w.showing("¿Con cuál seguimos?", "Dos")
	w.send("\r") // the one searched for, for this chat
	gone("the model chosen", "¿Con cuál seguimos?")
	w.showing("Dos")
	mention()
	w.showing("Dos no ve imágenes")
	w.send("\r") // nothing is sent: the models to change to
	w.showing("¿Con cuál seguimos?")
	w.send("\x1b")
	gone("the list closed", "¿Con cuál seguimos?")
	w.showing("Dos no ve imágenes")
	w.send("\x7f\x7f") // the space and the tag
	gone("the image taken out", "Dos no ve imágenes")
	w.send("sin imagen\r")
	w.showing("eco:sin imagen")
	w.quit()

	// a long path wraps in the box
	pathShown := func(screen string) bool {
		flat := strings.Join(strings.FieldsFunc(screen, func(r rune) bool { return strings.ContainsRune(" \n│", r) }), "")
		return strings.Contains(flat, `tecleada.png"`)
	}

	// a dragged path that comes as keys, in a new chat
	typed := filepath.Join(outside, "tecleada.png")
	writePNG(t, typed, 60, 20)
	quoted := `"` + typed + `"`
	const tag = "[imagen 1]  60 x 20  tecleada.png"
	w.start() // with the model chosen above, which was saved
	w.showing("dos", "¿Qué hacemos?")
	// at once: on Windows it is taken for dragged, and elsewhere it is text
	w.send(quoted)
	if runtime.GOOS == "windows" {
		w.showing(tag)
		w.send("\x1a") // Ctrl+Z gives the path back
		w.shows("the path back", func(screen string) bool {
			return !strings.Contains(screen, tag) && pathShown(screen)
		})
	} else {
		w.shows("the path", pathShown)
	}
	w.send("\x03") // clears the box
	w.shows("the box cleared", func(screen string) bool { return !pathShown(screen) })
	// letter by letter it is not touched
	for _, r := range quoted {
		w.send(string(r))
		time.Sleep(60 * time.Millisecond)
	}
	w.shows("the path", pathShown)
	time.Sleep(time.Second) // longer than what waits for a burst
	if screen := w.s.Shown(); strings.Contains(screen, "60 x 20") {
		t.Fatalf("a typed path was taken for an image:\n%s", screen)
	}
	w.send("\x03")
	w.shows("the box cleared", func(screen string) bool { return !pathShown(screen) })
	w.quit()
}
