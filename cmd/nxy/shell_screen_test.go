package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// shows waits until what is seen on the terminal, not what was written to it,
// is as wanted.
func (w *shellWorld) shows(what string, wanted func(screen string) bool) {
	w.t.Helper()
	for end := time.Now().Add(shellWait); ; time.Sleep(20 * time.Millisecond) {
		screen := w.s.Shown()
		if wanted(screen) {
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("not seen: %s\n%s", what, screen)
		}
	}
}

func (w *shellWorld) showing(texts ...string) {
	w.t.Helper()
	w.shows(strings.Join(texts, ", "), func(screen string) bool {
		for _, text := range texts {
			if !strings.Contains(screen, text) {
				return false
			}
		}
		return true
	})
}

func (w *shellWorld) resize(cols, rows int) {
	w.t.Helper()
	if err := w.s.Resize(cols, rows); err != nil {
		w.t.Fatal(err)
	}
}

// restored waits for the program to leave and checks that the terminal is as it
// was, with the chat written in it.
func (w *shellWorld) restored() {
	w.t.Helper()
	if code, err := w.s.Wait(shellWait); err != nil || code != 0 {
		w.t.Fatalf("exit %d, %v\n%s", code, err, w.s.Shown())
	}
	w.shows("the terminal as it was", func(screen string) bool {
		return !w.s.Alternate() && !w.s.CursorHidden() &&
			strings.Contains(screen, "eco:hola") && strings.Contains(screen, "nxy shell --resume ")
	})
}

// TestShellScreen is a whole use of the shell, reading the screen.
func TestShellScreen(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Base(dir)
	// a chat for the start to offer
	w.open()
	w.send("anterior\r")
	w.expect("eco:anterior")
	w.quit()

	w.start()
	w.resize(150, 44)
	// the start: the header, the big dog and the chat to go on with
	w.showing(project, "Seguir una charla", "anterior")
	// smaller and bigger again, the start is as it was on opening
	time.Sleep(time.Second) // what is read apart has come
	var opened string
	w.shows("the start", func(screen string) bool { opened = screen; return dogShown(screen) == 0 })
	w.resize(60, 12)
	time.Sleep(time.Second) // it is drawn small before it grows again
	w.resize(150, 44)
	w.shows("the start as it was:\n"+opened, func(screen string) bool { return screen == opened })

	// the chat, with the panel beside
	w.send("hola\r")
	w.showing("eco:hola", "falso")
	paneled := func(screen string) bool { return strings.Contains(screen, "├") }
	w.shows("the panel", paneled)

	// a permission
	w.send("corre:uno\r")
	w.showing("Te pide permiso", "› ")
	time.Sleep(time.Second)
	w.send("\r")
	w.showing("fin1:si")

	// the wheel
	lines := make([]string, 60)
	for i := range lines {
		lines[i] = "renglon" + string(rune('a'+i/26)) + string(rune('a'+i%26))
	}
	first, last := lines[0], lines[len(lines)-1]
	w.send("\x1b[200~" + strings.Join(lines, "\r") + "\x1b[201~")
	time.Sleep(500 * time.Millisecond)
	w.send("\r")
	w.showing("eco:" + first)
	w.shows("the end of the chat", func(screen string) bool { return !strings.Contains(screen, "eco:hola") })
	for range 60 {
		w.send("\x1b[<64;10;10M")
	}
	w.showing("eco:hola")
	for range 60 {
		w.send("\x1b[<65;10;10M")
	}
	w.shows("the end again", func(screen string) bool {
		return !strings.Contains(screen, "eco:hola") && strings.Contains(screen, last)
	})

	// smaller: the dog gives way first and then the panel
	w.resize(120, 30)
	w.shows("the panel without the big dog", func(screen string) bool {
		return paneled(screen) && dogShown(screen) != 0 && strings.Contains(screen, last)
	})
	w.resize(90, 30)
	w.shows("no panel", func(screen string) bool { return !paneled(screen) && strings.Contains(screen, "Uno") })
	w.resize(150, 44)
	w.shows("the panel back", func(screen string) bool {
		return paneled(screen) && strings.Contains(screen, last)
	})

	// the terminal is lent once the turn ends, and the screen is drawn again
	w.showing("Terminó")
	w.send("/login nuevo\r")
	w.choose("Con una clave", down, down, "\r")
	w.showing("clave para key-nuevo")
	w.send(secretKey + "\r")
	w.shows("the shell again", func(screen string) bool {
		return strings.Contains(screen, "Entraste a Nuevo.") && strings.Contains(screen, project) && paneled(screen)
	})

	w.send("/exit\r")
	w.restored()

	// and by Ctrl+C
	w.start("--continue")
	w.resize(150, 44)
	w.showing(project, "eco:"+first)
	w.send("\x03")
	w.showing("otra")
	w.send("\x03")
	w.restored()

	// the mode is on the screen while it is not Manual
	w.start("--mode", "yolo")
	w.resize(150, 44)
	w.showing(project, "modo Yolo")
	w.send("/mode manual\r")
	w.shows("no mode", func(screen string) bool {
		return strings.Contains(screen, "Manual") && !strings.Contains(screen, "modo Yolo")
	})
	w.quit()
}

// dogShown is the biggest drawing of the dog that is whole on the screen, 0 the
// big one, or -1 if there is none.
func dogShown(screen string) int {
	for i, art := range render.Dogs(true) {
		whole := true
		for _, cells := range art {
			row := ""
			for _, c := range cells {
				row += c.Text
			}
			whole = whole && strings.Contains(screen, strings.TrimSpace(row))
		}
		if whole {
			return i
		}
	}
	return -1
}

// TestShellWindow is what the person opens: under the name at the start, and a
// window over a chat, which takes all of a small screen.
func TestShellWindow(t *testing.T) {
	const title, name = "¿Con cuál seguimos?", "█▄  █ ▀▄ ▄▀ █   █"
	w := newShellWorld(t)
	w.start()
	w.resize(150, 44)
	// settled is the screen once nothing else comes to it
	settled := func(what string, wanted func(screen string) bool) (seen string) {
		t.Helper()
		w.shows(what, wanted)
		time.Sleep(time.Second)
		w.shows(what, func(screen string) bool { seen = screen; return wanted(screen) })
		return seen
	}
	asBefore := func(what, before string) {
		t.Helper()
		w.shows(what+":\n"+before, func(screen string) bool { return screen == before })
	}

	// the start, with the big dog, and a list under the name
	start := settled("the start", func(screen string) bool {
		return dogShown(screen) == 0 && strings.Contains(screen, "Uno")
	})
	w.send("/model\r")
	w.shows("the list under the dog and the name", func(screen string) bool {
		at := strings.Index(screen, name)
		return dogShown(screen) >= 0 && at >= 0 && strings.Index(screen, title) > at
	})
	w.send("\x1b")
	asBefore("the start again", start)

	// over a chat, which stays behind
	w.send("hola\r")
	chat := settled("the chat", func(screen string) bool {
		return strings.Contains(screen, "eco:hola") && strings.Contains(screen, "├")
	})
	w.send("/model\r")
	over := func(screen string) bool {
		return strings.Contains(screen, title) && strings.Contains(screen, "eco:hola")
	}
	open := settled("the window over the chat", over)
	w.resize(70, 20)
	w.shows("the list on all of a small screen", func(screen string) bool {
		return strings.Contains(screen, title) && !strings.Contains(screen, "eco:hola")
	})
	w.resize(150, 44)
	asBefore("the window again", open)
	w.send("\x1b")
	asBefore("the whole chat again", chat)
	w.quit()
}

// TestShellColors: how much color the terminal is given.
func TestShellColors(t *testing.T) {
	for _, c := range []struct {
		name, system string
		env          map[string]string
		want         canvas.Level
	}{
		{"NO_COLOR wins", "windows", map[string]string{"NO_COLOR": "1", "COLORTERM": "truecolor"}, canvas.NoColor},
		{"a dumb terminal", "linux", map[string]string{"TERM": "dumb"}, canvas.NoColor},
		{"the console of Windows", "windows", nil, canvas.TrueColor},
		{"says truecolor", "linux", map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}, canvas.TrueColor},
		{"says 24bit", "darwin", map[string]string{"COLORTERM": "24bit"}, canvas.TrueColor},
		{"says nothing", "linux", map[string]string{"TERM": "xterm-256color"}, canvas.Color256},
		{"without TERM", "darwin", nil, canvas.Color256},
	} {
		if got := shellColors(func(name string) string { return c.env[name] }, c.system); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
