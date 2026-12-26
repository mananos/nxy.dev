package shell

import (
	"context"
	"io/fs"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// chosen are files read by their full path.
type chosen map[string][]byte

func (chosen) List(context.Context) []string { return nil }
func (chosen) Read(string) ([]byte, error)   { return nil, fs.ErrNotExist }
func (c chosen) ReadPath(path string) ([]byte, error) {
	data, ok := c[path]
	switch {
	case !ok:
		return nil, fs.ErrNotExist
	case data == nil:
		return nil, words.NewFault("shell.image.keys")
	}
	return data, nil
}

func TestDrop(t *testing.T) {
	const (
		ctrlV = "\x16"
		ctrlZ = "\x1a"
	)
	folderOf := "/fotos/"
	if runtime.GOOS == "windows" {
		folderOf = `C:\fotos\`
	}
	var (
		one, other  = folderOf + "a.png", folderOf + "b c.png"
		keys, wrong = folderOf + "keys.png", folderOf + "wrong.png"
		missing     = folderOf + "no.png"
	)
	open := func(t *testing.T) (*world, clip, seeing) {
		t.Helper()
		e := newEngine()
		s := seeing{e, make(chan []chat.Image, 10)}
		files := chosen{one: drawing_(t, 40, 30, false), other: drawing_(t, 50, 30, false), keys: nil, wrong: []byte("nada")}
		w, c := startPaste(t, e, Config{Chat: s, Files: files})
		return w, c, s
	}
	drop := func(w *world, text string) { w.type_("\x1b[200~" + text + "\x1b[201~") }
	sends := func(w *world, s seeing, text string, widths ...int) {
		w.t.Helper()
		w.gets(text)
		images := <-s.images
		if len(images) != len(widths) {
			w.t.Fatalf("%d images, want %d", len(images), len(widths))
		}
		for i, image := range images {
			if image.Width != widths[i] {
				w.t.Fatalf("image %d of width %d, want %d", i, image.Width, widths[i])
			}
		}
	}

	t.Run("one is added, with its name", func(t *testing.T) {
		w, _, s := open(t)
		w.type_("mira ")
		drop(w, one)
		w.find("40 x 30  a.png")
		w.type_("\r")
		sends(w, s, "mira [imagen 1]", 40)
	})

	t.Run("several, parted by a space, and an Enter behind waits", func(t *testing.T) {
		w, _, s := open(t)
		drop(w, `"`+one+`" "`+other+`"`)
		w.find("[imagen 1] [imagen 2]")
		w.type_("\r")
		sends(w, s, "[imagen 1] [imagen 2]", 40, 50)
	})

	t.Run("read from the clipboard too", func(t *testing.T) {
		w, c, s := open(t)
		w.type_(ctrlV)
		c.reads(t, false, clipped{text: one})
		w.find("[imagen 1]")
		w.type_("\r")
		sends(w, s, "[imagen 1]", 40)
	})

	t.Run("one that is not there leaves all as text", func(t *testing.T) {
		w, _, s := open(t)
		text := `"` + one + `" "` + missing + `"`
		drop(w, text)
		w.find("no.png")
		w.type_("\r")
		sends(w, s, text)
	})

	t.Run("one with keys leaves the text", func(t *testing.T) {
		w, _, s := open(t)
		drop(w, keys)
		w.find("keys.png")
		w.type_("\r")
		sends(w, s, keys)
	})

	t.Run("one that cannot be read is told, and does not send what waited", func(t *testing.T) {
		w, _, s := open(t)
		w.type_("\x1b[200~" + wrong + "\x1b[201~\r")
		w.find("Quedó como texto")
		w.nothingSent()
		w.type_("\r")
		sends(w, s, wrong)
	})

	t.Run("an answer to a question takes the text", func(t *testing.T) {
		w, _, _ := open(t)
		w.happen(question("i", chat.Ask{Kind: chat.AskInput, Title: "Nombre"}))
		w.find("Nombre")
		drop(w, one)
		w.find("a.png")
		w.type_("\r")
		w.answers("i", chat.Answer{Value: one})
	})

	// typed: what arrives as keys, as a file dragged into cmd does
	added := func(w *world) {
		w.t.Helper()
		w.find("40 x 30  a.png")
	}
	kept := func(w *world) {
		w.t.Helper()
		time.Sleep(200 * time.Millisecond)
		if seen := w.frame(); strings.Contains(seen, "[imagen 1]") {
			w.t.Fatalf("it was taken for dragged:\n%s", seen)
		}
	}
	onWindows := func(t *testing.T) {
		t.Helper()
		if runtime.GOOS != "windows" {
			t.Skip("only Windows gives a dragged file as keys")
		}
	}

	t.Run("typed at once it is added, and Ctrl+Z gives the path back", func(t *testing.T) {
		onWindows(t)
		w, _, s := open(t)
		w.type_(one)
		added(w)
		w.type_(ctrlZ)
		w.until("the path back", func(seen string) bool { return !strings.Contains(seen, "[imagen 1]") })
		w.type_("\r")
		sends(w, s, one)
	})

	t.Run("in two reads", func(t *testing.T) {
		onWindows(t)
		w, _, s := open(t)
		w.type_(one[:5])
		w.type_(one[5:])
		added(w)
		w.type_("\r")
		sends(w, s, "[imagen 1]", 40)
	})

	t.Run("an Enter in the same read waits for it", func(t *testing.T) {
		onWindows(t)
		w, _, s := open(t)
		w.type_(one + "\r")
		sends(w, s, "[imagen 1]", 40)
	})

	t.Run("letter by letter it is text", func(t *testing.T) {
		w, _, s := open(t)
		for _, r := range one {
			w.type_(string(r))
			time.Sleep(30 * time.Millisecond)
		}
		kept(w)
		w.type_("\r")
		sends(w, s, one)
	})

	t.Run("outside Windows, typed at once it is text", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows takes it")
		}
		w, _, s := open(t)
		w.type_(one)
		kept(w)
		w.type_("\r")
		sends(w, s, one)
	})
}

// keeping is a terminal that keeps Ctrl+V for its own paste.
type keeping struct{ *screen }

func (keeping) TakesCtrlV() bool { return true }

// TestDropConsole: what the consoles of Windows do with an image. Pasted or as
// keys, Ctrl+Z gives the path back and then takes it out; and the row of keys
// names the one that pastes there.
func TestDropConsole(t *testing.T) {
	path := "/fotos/b c.png"
	if runtime.GOOS == "windows" {
		path = `C:\fotos\b c.png`
	}
	written := `"` + path + `"`
	open := func(t *testing.T, terminal func(*screen) Screen) *world {
		t.Helper()
		e := newEngine()
		w := &world{t: t, screen: &screen{input: make(chan []byte), cols: 100, rows: 30}, engine: e, done: make(chan error, 1)}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		c := Config{Screen: terminal(w.screen), NoColor: true, Guard: -1, Words: words.New("es"),
			Chat: e, Files: chosen{path: drawing_(t, 50, 30, false)}}
		go func() { w.done <- Run(ctx, c) }()
		return w
	}
	plain := func(s *screen) Screen { return s }
	drops := map[string]string{"pasted": "\x1b[200~" + written + "\x1b[201~"}
	if runtime.GOOS == "windows" {
		drops["as keys"] = written
	}
	for name, dropped := range drops {
		t.Run(name, func(t *testing.T) {
			w := open(t, plain)
			w.type_(dropped)
			w.find("50 x 30  b c.png")
			w.type_("\x1a")
			w.until("the path back", func(seen string) bool {
				return !strings.Contains(seen, "[imagen 1]") && strings.Contains(seen, `b c.png"`)
			})
			w.type_("\x1a")
			w.until("the path out", func(seen string) bool { return !strings.Contains(seen, "b c.png") })
		})
	}
	for want, terminal := range map[string]func(*screen) Screen{
		"Ctrl+V pega": plain,
		"Alt+V pega":  func(s *screen) Screen { return keeping{s} },
	} {
		t.Run(want, func(t *testing.T) {
			w := open(t, terminal)
			w.type_(drops["pasted"])
			w.find(want)
		})
	}
}
