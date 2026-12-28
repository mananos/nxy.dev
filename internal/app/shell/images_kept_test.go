package shell

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// picky is a conversation that tells the images of each message, with a model
// that sees them and one that does not.
type picky struct {
	seeing
	chosen chan string
}

func (p picky) Models() ([]chat.ModelInfo, error) {
	sees, blind := true, false
	return []chat.ModelInfo{
		{Provider: "p", ID: "ciego", Name: "Ciego", Images: &blind},
		{Provider: "p", ID: "vidente", Name: "Vidente", Images: &sees},
	}, nil
}

func (p picky) SetModel(provider, id string) error {
	p.chosen <- provider + "/" + id
	return nil
}

// signedImages is a signer that tells the images of each message.
type signedImages struct {
	*signer
	images chan []chat.Image
}

func (s signedImages) Send(text string, images ...chat.Image) error {
	s.images <- images
	return s.signer.Send(text)
}

func TestImagesKept(t *testing.T) {
	const (
		ctrlV = "\x16"
		ctrlC = "\x03"
		ctrlQ = "\x11"
		ctrlR = "\x12"
		esc   = "\x1b"
		home  = "\x1b[H"
		warns = "Ciego no ve imágenes"
	)
	open := func(t *testing.T) (*world, clip, picky) {
		t.Helper()
		e := newEngine()
		p := picky{seeing{e, make(chan []chat.Image, 10)}, make(chan string, 10)}
		w, c := startPaste(t, e, Config{Chat: p})
		return w, c, p
	}
	paste := func(t *testing.T, w *world, c clip, width int, seen string) {
		t.Helper()
		w.type_(ctrlV)
		c.reads(t, false, clipped{image: drawing_(t, width, 30, false)})
		w.find(seen)
	}
	// sends waits for a message with that text and images of those widths
	sends := func(w *world, images chan []chat.Image, text string, widths ...int) []chat.Picture {
		w.t.Helper()
		w.gets(text)
		var got []chat.Picture
		for _, image := range <-images {
			if len(image.Data) == 0 {
				w.t.Fatalf("an image without data: %+v", image.Picture)
			}
			got = append(got, image.Picture)
		}
		if len(got) != len(widths) {
			w.t.Fatalf("%d images, want %d", len(got), len(widths))
		}
		for i, p := range got {
			if p.Width != widths[i] {
				w.t.Fatalf("image %d of %d, want %d", i, p.Width, widths[i])
			}
		}
		return got
	}
	model := func(id string) chat.Event { return chat.Event{Type: chat.Model, Model: "p/" + id} }
	gone := func(w *world, text string) {
		w.t.Helper()
		w.until("without "+text, func(seen string) bool { return !strings.Contains(seen, text) })
	}

	t.Run("a model that does not see them says so, and Enter opens the list", func(t *testing.T) {
		w, c, p := open(t)
		w.happen(model("ciego"))
		w.type_("mira ")
		paste(t, w, c, 40, "[imagen 1]")
		w.find(warns)
		w.find("Retroceso saca la imagen")
		w.type_(home + "\r")
		w.find("¿Con cuál seguimos?")
		w.nothingSent()
		w.type_(esc)
		gone(w, "¿Con cuál seguimos?")
		w.find("mira [imagen 1]")
		// the cursor stayed where it was
		w.type_("ya ")
		w.find("ya mira [imagen 1]")
		w.type_(ctrlQ)
		w.find("¿Con cuál seguimos?")
		w.find("Vidente") // Enter chooses nothing while it loads
		w.type_("vid\r")
		select {
		case got := <-p.chosen:
			if got != "p/vidente" {
				t.Fatalf("chose %s", got)
			}
		case <-time.After(wait):
			t.Fatalf("no model was chosen:\n%s", w.frame())
		}
		gone(w, warns)
		w.find("ya mira [imagen 1]")
		w.type_("\r")
		sends(w, p.images, "ya mira [imagen 1]", 40)
	})

	t.Run("without the image the warning goes", func(t *testing.T) {
		w, c, p := open(t)
		w.happen(model("ciego"))
		paste(t, w, c, 40, warns)
		w.type_("\x7f")
		gone(w, warns)
		w.type_("hola\r")
		sends(w, p.images, "hola")
	})

	t.Run("one that waited goes back if the model changed", func(t *testing.T) {
		w, c, p := open(t)
		w.happen(model("vidente"))
		w.type_("uno\r")
		sends(w, p.images, "uno")
		paste(t, w, c, 40, "[imagen 1]")
		w.type_("\r")
		w.happen(model("ciego"))
		w.accept(nil)
		w.find("> [imagen 1]")
		w.find(warns)
		w.nothingSent()
		w.happen(model("vidente"))
		gone(w, warns)
		w.type_("\r")
		sends(w, p.images, "[imagen 1]", 40)
	})

	t.Run("an unknown command keeps them", func(t *testing.T) {
		w, c, p := open(t)
		w.type_("/nada ")
		paste(t, w, c, 40, "[imagen 1]")
		w.type_("\r")
		// the box holds it before the Enter too: what tells that it came back is the warning
		w.find("No conozco /nada")
		w.find("> /nada [imagen 1]")
		w.type_(home + "ver \r")
		sends(w, p.images, "ver /nada [imagen 1]", 40)
	})

	t.Run("one that waits for a login keeps them, also with the box emptied", func(t *testing.T) {
		images := make(chan []chat.Image, 10)
		var c clip
		s := startSigning(t, "es", succeeds, func(cfg *Config) {
			c = clip{cfg.Screen.(*screen), make(chan bool, 10), make(chan clipped, 10)}
			cfg.Screen = c
			cfg.Chat = signedImages{cfg.Chat.(*signer), images}
		})
		s.happen(chat.Event{Type: chat.Model, Model: "puesto/usado"})
		paste(t, s.world, c, 40, "[imagen 1]")
		s.type_("\r")
		sends(s.world, images, "[imagen 1]", 40)
		s.accept(&chat.Problem{Trouble: chat.TroubleLogin, Err: errors.New("vencida")})
		s.expect("vencida")
		s.find("> [imagen 1]")
		s.type_(ctrlC)
		s.type_("/login solo\r")
		s.entered("solo key")
		s.expect("Entraste a Solo Clave.")
		s.find("> [imagen 1]")
		s.type_("\r")
		sends(s.world, images, "[imagen 1]", 40)
	})

	t.Run("a stop gives each queued one its images", func(t *testing.T) {
		w, c, p := open(t)
		w.happen(chat.Event{Type: chat.TurnStarted})
		paste(t, w, c, 40, "[imagen 1]")
		w.type_(ctrlQ) // for later
		sends(w, p.images, later+"[imagen 1]", 40)
		w.accept(nil)
		paste(t, w, c, 50, "[imagen 1]")
		w.type_("\r") // now
		sends(w, p.images, "[imagen 1]", 50)
		w.accept(nil)
		queue := chat.Pending{Steering: []string{"[imagen 1]"}, FollowUp: []string{"[imagen 1]"}}
		w.happen(chat.Event{Type: chat.Queue, Queue: &queue})
		w.type_(esc)
		w.asked()
		w.engine.stopped <- queue
		w.find("> [imagen 1]")
		w.find("[imagen 2]")
		w.happen(chat.Event{Type: chat.Queue}, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		w.find("Frenado.")
		w.type_("\r")
		sends(w, p.images, "[imagen 1]\n[imagen 2]", 50, 40)
	})

	failed := func(w *world, text string, pictures []chat.Picture) {
		w.t.Helper()
		w.happen(chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.User, ID: "u", Text: text, Images: pictures},
			chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: chat.TroubleCut, Text: "se cayó"})
		w.find("se cayó")
	}

	t.Run("trying again sends them again", func(t *testing.T) {
		w, c, p := open(t)
		paste(t, w, c, 40, "[imagen 1]")
		w.type_("\r")
		pictures := sends(w, p.images, "[imagen 1]", 40)
		w.accept(nil)
		failed(w, "[imagen 1]", pictures)
		w.find("Ctrl+R reintentar")
		w.type_(ctrlR)
		sends(w, p.images, "[imagen 1]", 40)
	})

	t.Run("one whose images are gone is not offered to be tried again", func(t *testing.T) {
		w, _, _ := open(t)
		failed(w, "[imagen 1]", []chat.Picture{{Width: 40, Height: 30}})
		if strings.Contains(w.frame(), "Ctrl+R") {
			t.Fatalf("offered:\n%s", w.frame())
		}
		w.type_(ctrlR)
		w.nothingSent()
	})
}
