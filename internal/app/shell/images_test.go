package shell

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// seeing is a conversation that tells the images of each message.
type seeing struct {
	*engine
	images chan []chat.Image
}

func (s seeing) Send(text string, images ...chat.Image) error {
	s.images <- images
	return s.engine.Send(text)
}

func (s seeing) SendLater(text string, images ...chat.Image) error {
	s.images <- images
	return s.engine.SendLater(text)
}

// folder are files of a project, each read once the gate lets it, if there is one.
type folder struct {
	data map[string][]byte
	gate chan struct{}
}

func (f folder) List(context.Context) (names []string) {
	for name := range f.data {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (f folder) Read(name string) ([]byte, error) {
	if f.gate != nil {
		<-f.gate
	}
	if data := f.data[name]; data != nil {
		return data, nil
	}
	return nil, words.NewFault("shell.image.keys")
}

func (f folder) ReadPath(string) ([]byte, error) { return nil, words.NewFault("shell.image.outside") }

// viewed are files that can also show an image.
type viewed struct {
	folder
	open func(chat.Image) error
}

func (v viewed) OpenImage(image chat.Image) error { return v.open(image) }

func drawing_(t *testing.T, width, height int, noise bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := range img.Pix {
		switch {
		case i%4 == 3:
			img.Pix[i] = 0xff
		case noise:
			img.Pix[i] = byte(rand.Uint32())
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestImages(t *testing.T) {
	const (
		ctrlV     = "\x16"
		ctrlC     = "\x03"
		left      = "\x1b[D"
		home      = "\x1b[H"
		end       = "\x1b[F"
		backspace = "\x7f"
	)
	shot := func(width int) clipped { return clipped{image: drawing_(t, width, 30, false)} }
	open := func(t *testing.T, files Files) (*world, clip, seeing) {
		t.Helper()
		e := newEngine()
		s := seeing{e, make(chan []chat.Image, 10)}
		w, c := startPaste(t, e, Config{Chat: s, Files: files})
		return w, c, s
	}
	// sends waits for a message with that text and images of those widths
	sends := func(w *world, s seeing, text string, widths ...int) {
		w.t.Helper()
		w.gets(text)
		var got []int
		for _, image := range <-s.images {
			if len(image.Data) == 0 || image.Type == "" {
				w.t.Fatalf("an image without data: %+v", image.Picture)
			}
			got = append(got, image.Width)
		}
		if !slices.Equal(got, widths) {
			w.t.Fatalf("images of %v, want %v", got, widths)
		}
	}
	paste := func(t *testing.T, w *world, c clip, got clipped, seen string) {
		t.Helper()
		w.type_(ctrlV)
		c.reads(t, false, got)
		w.find(seen)
	}

	t.Run("it goes where the cursor was", func(t *testing.T) {
		w, c, s := open(t, nil)
		w.type_("ab" + left)
		paste(t, w, c, shot(40), "a[imagen 1]b")
		w.find("40 x 30")
		w.type_("\r")
		sends(w, s, "a[imagen 1]b", 40)
		// it is seen under its text while the engine does not have it
		w.until("the message on its way", func(seen string) bool { return strings.Contains(seen, "▌  [imagen 1]  40 x 30") })
	})

	t.Run("an Enter while it is read sends it, and the tag alone is a message", func(t *testing.T) {
		w, c, s := open(t, nil)
		w.type_(ctrlV + "\r")
		c.waits(t, false)
		w.nothingSent()
		c.give <- shot(40)
		sends(w, s, "[imagen 1]", 40)
	})

	t.Run("several go in the order of their tags, and one erased does not", func(t *testing.T) {
		w, c, s := open(t, nil)
		paste(t, w, c, shot(40), "[imagen 1]")
		paste(t, w, c, shot(50), "[imagen 2]")
		w.type_(home)
		paste(t, w, c, shot(60), "[imagen 3]")
		w.type_(end + backspace + "\r")
		sends(w, s, "[imagen 1][imagen 2]", 60, 40)
	})

	t.Run("Ctrl+C empties it all", func(t *testing.T) {
		w, c, s := open(t, nil)
		paste(t, w, c, shot(40), "[imagen 1]")
		w.type_(ctrlC + "x\r")
		sends(w, s, "x")
	})

	t.Run("a shrunk one says the size it had", func(t *testing.T) {
		w, c, _ := open(t, nil)
		paste(t, w, c, shot(2100), "[imagen 1]")
		w.find("era 2100 x 30")
	})

	t.Run("a rejected one says why, and does not send what waited", func(t *testing.T) {
		w, c, s := open(t, nil)
		w.type_("hola " + ctrlV + "\r")
		c.reads(t, false, clipped{image: []byte("nada")})
		w.find("No es una imagen de un formato")
		w.nothingSent()
		w.type_("\r")
		sends(w, s, "hola ")
	})

	t.Run("a message has a cap", func(t *testing.T) {
		w, c, s := open(t, nil)
		big := clipped{image: drawing_(t, 1000, 900, true)}
		paste(t, w, c, big, "[imagen 1]")
		paste(t, w, c, big, "[imagen 2]")
		paste(t, w, c, big, "No entra otra imagen")
		w.type_("\r")
		sends(w, s, "[imagen 1][imagen 2]", 1000, 1000)
	})

	t.Run("a question takes none", func(t *testing.T) {
		w, c, s := open(t, nil)
		w.happen(question("i", chat.Ask{Kind: chat.AskInput, Title: "Nombre"}))
		w.find("Nombre")
		w.type_(ctrlV)
		c.reads(t, false, shot(40))
		w.find("Acá no se puede sumar una imagen")
		w.type_("juan\r")
		w.answers("i", chat.Answer{Value: "juan"})
		w.type_("x\r")
		sends(w, s, "x")
	})

	t.Run("a command of the shell with one does not run", func(t *testing.T) {
		w, c, s := open(t, nil)
		w.type_("/help ")
		paste(t, w, c, shot(40), "[imagen 1]")
		w.type_("\r")
		w.find("/help no lleva imágenes")
		w.find("/help [imagen 1]")
		w.nothingSent()
		w.type_(home + "ver \r")
		sends(w, s, "ver /help [imagen 1]", 40)
	})

	t.Run("one that does not get there comes back with it", func(t *testing.T) {
		w, c, s := open(t, nil)
		paste(t, w, c, shot(40), "[imagen 1]")
		w.type_("\r")
		sends(w, s, "[imagen 1]", 40)
		w.accept(errors.New("se cortó"))
		w.find("se cortó")
		w.type_("\r")
		sends(w, s, "[imagen 1]", 40)
	})

	t.Run("one chosen with @ takes the place of the mention, with its name", func(t *testing.T) {
		files := folder{data: map[string][]byte{"docs/foto.png": drawing_(t, 40, 30, false)}, gate: make(chan struct{})}
		w, _, s := open(t, files)
		w.type_("mirá @fo")
		w.find("docs/foto.png")
		w.type_("\r\r") // the second one waits for the image
		w.nothingSent()
		files.gate <- struct{}{}
		sends(w, s, "mirá [imagen 1] ", 40)
		w.find("40 x 30  docs/foto.png")
	})

	t.Run("one that @ cannot read leaves its path and says why", func(t *testing.T) {
		w, _, s := open(t, folder{data: map[string][]byte{"no.png": nil}})
		w.type_("@no")
		w.find("no.png")
		w.type_("\r")
		w.find("tiene claves")
		w.type_("\r")
		sends(w, s, "no.png ")
	})

	t.Run("another file writes its path", func(t *testing.T) {
		w, _, s := open(t, folder{data: map[string][]byte{"a.txt": []byte("x")}})
		w.type_("@a")
		w.find("a.txt")
		w.type_("\r\r")
		sends(w, s, "a.txt ")
	})

	t.Run("the help tells how, in both languages", func(t *testing.T) {
		for _, lang := range []string{"es", "en"} {
			if said := words.New(lang).Say("shell.help"); !strings.Contains(said, "Alt+V") {
				t.Errorf("%s: the help does not tell how to add an image:\n%s", lang, said)
			}
		}
	})
}

func TestOpenImage(t *testing.T) {
	const (
		ctrlV = "\x16"
		ctrlG = "\x07"
		ctrlC = "\x03"
		home  = "\x1b[H"
		right = "\x1b[C"
	)
	open := func(t *testing.T, fails error) (*world, clip, chan int) {
		t.Helper()
		opened := make(chan int, 10) // the width of each
		w, c := startPaste(t, newEngine(), Config{Files: viewed{open: func(image chat.Image) error {
			opened <- image.Width
			return fails
		}}})
		return w, c, opened
	}
	paste := func(t *testing.T, w *world, c clip, width int, seen string) {
		t.Helper()
		w.type_(ctrlV)
		c.reads(t, false, clipped{image: drawing_(t, width, 30, false)})
		w.find(seen)
	}
	opens := func(t *testing.T, w *world, opened chan int, width int) {
		t.Helper()
		w.type_(ctrlG)
		select {
		case got := <-opened:
			if got != width {
				t.Fatalf("opened the one of %d, want %d", got, width)
			}
		case <-time.After(wait):
			t.Fatalf("nothing was opened:\n%s", w.frame())
		}
	}

	t.Run("the one the cursor touches, or else the last", func(t *testing.T) {
		w, c, opened := open(t, nil)
		paste(t, w, c, 40, "[imagen 1]")
		paste(t, w, c, 50, "[imagen 2]")
		w.type_("xy")
		opens(t, w, opened, 50) // touching none
		w.type_(home)
		opens(t, w, opened, 40) // ahead of the cursor
		w.type_(right)
		opens(t, w, opened, 50)
	})

	t.Run("without images nothing is done", func(t *testing.T) {
		w, c, opened := open(t, nil)
		w.type_(ctrlG + "x")
		w.find("x")
		w.type_(ctrlC)
		paste(t, w, c, 60, "[imagen 1]")
		opens(t, w, opened, 60)
	})

	t.Run("a question takes the key", func(t *testing.T) {
		w, c, opened := open(t, nil)
		paste(t, w, c, 40, "[imagen 1]")
		w.happen(question("i", chat.Ask{Kind: chat.AskInput, Title: "Nombre"}))
		w.find("Nombre")
		w.type_(ctrlG + "juan\r")
		w.answers("i", chat.Answer{Value: "juan"})
		if len(opened) != 0 {
			t.Fatal("opened with a question open")
		}
	})

	t.Run("one that cannot be opened says why", func(t *testing.T) {
		w, c, opened := open(t, words.NewFault("shell.image.remote"))
		paste(t, w, c, 40, "[imagen 1]")
		opens(t, w, opened, 40)
		w.find("Por SSH no se puede abrir")
	})
}
