package pi

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// seeing is the mode of the fake where its models say what they take.
const seeing = fakeModeVar + "=con imágenes"

func shot(name, data string, width int) chat.Image {
	return chat.Image{Picture: chat.Picture{Name: name, Width: width, Height: 10}, Type: "image/png", Data: []byte(data)}
}

// said is the messages of the person, as the events told them.
func (c *client) said() []chat.Event {
	var out []chat.Event
	for _, e := range c.events {
		if e.Type == chat.User {
			out = append(out, e)
		}
	}
	return out
}

// carried is the commands with images the fake received.
func (c *client) carried() []fakeEntry {
	var out []fakeEntry
	for _, e := range c.received() {
		if len(e.Images) > 0 {
			out = append(out, e)
		}
	}
	return out
}

func TestImages(t *testing.T) {
	one, two := shot("uno.png", "primera", 30), shot("", "segunda", 40)
	two.Type = "image/jpeg"
	both := []fakeImage{{"image", []byte("primera"), "image/png"}, {"image", []byte("segunda"), "image/jpeg"}}
	const text = "mirá [imagen 1] y [imagen 2]"

	// wantDelivered checks that the command took both, in order, and that the
	// message of the person came back with what is saved of them.
	wantDelivered := func(t *testing.T, c *client, kind string) {
		t.Helper()
		got := c.carried()
		if len(got) != 1 || got[0].Type != kind || got[0].Message != text || !reflect.DeepEqual(got[0].Images, both) {
			t.Fatalf("commands = %+v", got)
		}
		users := c.said()
		last := users[len(users)-1]
		if last.Text != text || !reflect.DeepEqual(last.Images, []chat.Picture{one.Picture, two.Picture}) {
			t.Fatalf("message = %q %+v", last.Text, last.Images)
		}
	}
	give := func(t *testing.T, send func(string, ...chat.Image) error, text string, images ...chat.Image) {
		t.Helper()
		if err := send(text, images...); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("at rest", func(t *testing.T) {
		c := open(t, Options{})
		give(t, c.s.Send, text, one, two)
		c.until(ofType(chat.TurnEnded))
		wantDelivered(t, c, "prompt")
	})

	for name, later := range map[string]bool{"steering a turn": false, "following a turn up": true} {
		t.Run(name, func(t *testing.T) {
			c := open(t, Options{})
			c.send("largo")
			c.until(func(e chat.Event) bool { return e.Delta != "" })
			send := c.s.Send
			if later {
				send = c.s.SendLater
			}
			give(t, send, text, one, two)
			c.until(ofType(chat.TurnEnded))
			wantDelivered(t, c, "prompt")
		})
	}

	t.Run("while it sums up", func(t *testing.T) {
		c := open(t, Options{})
		c.send("compactando")
		c.until(ofType(chat.Compacting))
		give(t, c.s.Send, text, one, two)
		c.until(ofType(chat.TurnEnded))
		wantDelivered(t, c, "steer")
	})

	t.Run("the note of a shrunk one is not part of the message", func(t *testing.T) {
		c := open(t, Options{})
		give(t, c.s.Send, "achicada [imagen 1]", one)
		c.until(ofType(chat.TurnEnded))
		if got := c.said(); len(got) != 1 || got[0].Text != "achicada [imagen 1]" || !reflect.DeepEqual(got[0].Images, []chat.Picture{one.Picture}) {
			t.Fatalf("message = %+v", got)
		}
	})

	t.Run("two with the same text are told apart", func(t *testing.T) {
		c := open(t, Options{})
		give(t, c.s.Send, "[imagen 1]", one)
		c.until(ofType(chat.TurnEnded))
		give(t, c.s.Send, "[imagen 1]", two)
		c.until(ofType(chat.TurnEnded))
		got := c.said()
		if len(got) != 2 || !reflect.DeepEqual(got[1].Images, []chat.Picture{two.Picture}) {
			t.Fatalf("messages = %+v", got)
		}
	})

	t.Run("each model says if it sees them", func(t *testing.T) {
		c := open(t, Options{Env: []string{seeing}})
		got, err := c.s.Models()
		if err != nil || len(got) != 3 {
			t.Fatalf("models = %+v, %v", got, err)
		}
		if got[0].Images == nil || !*got[0].Images || got[1].Images == nil || *got[1].Images || got[2].Images != nil {
			t.Errorf("sees = %v %v %v", got[0].Images, got[1].Images, got[2].Images)
		}
	})

	refused := func(t *testing.T, c *client) {
		t.Helper()
		if err := c.s.Send(text, one, two); !errors.Is(err, ErrNoImages) {
			t.Fatalf("Send = %v, want ErrNoImages", err)
		}
		if err := c.s.SendLater(text, one, two); !errors.Is(err, ErrNoImages) {
			t.Fatalf("SendLater = %v, want ErrNoImages", err)
		}
		if got := c.carried(); len(got) != 0 {
			t.Fatalf("it was written: %+v", got)
		}
	}
	// sent checks that the images do go after changing to that model.
	sent := func(t *testing.T, c *client, provider, id string) {
		t.Helper()
		if err := c.s.SetModel(provider, id); err != nil {
			t.Fatal(err)
		}
		give(t, c.s.Send, text, one, two)
		c.until(ofType(chat.TurnEnded))
		wantDelivered(t, c, "prompt")
	}

	t.Run("a model that does not see them, known at the start", func(t *testing.T) {
		c := open(t, Options{Env: []string{seeing}, Model: "anthropic/sonnet"})
		refused(t, c)
		sent(t, c, "anthropic", "opus")
	})

	t.Run("a model that does not see them, known by the state", func(t *testing.T) {
		c := open(t, Options{Env: []string{fakeModeVar + "=sin ojos"}})
		refused(t, c)
		c.send("sin imágenes sale igual")
		c.until(ofType(chat.TurnEnded))
	})

	t.Run("a model that does not see them, chosen later", func(t *testing.T) {
		c := open(t, Options{Env: []string{seeing}})
		if err := c.s.SetModel("anthropic", "sonnet"); err != nil {
			t.Fatal(err)
		}
		refused(t, c)
		// of one that does not tell, it is left to Pi
		sent(t, c, "otro", "casa/chico")
	})

	t.Run("a line with the whole turn that is not read is not told", func(t *testing.T) {
		long := strings.Repeat("x", maxLine)
		in := `{"type":"agent_end","messages":"` + long + `"}` + "\n" +
			`{"type":"turn_end","message":"` + long + `"}` + "\n" +
			`{"type":"message_end","message":"` + long + `"}` + "\n" + "{}\n"
		lines, dropped := 0, 0
		if err := readLines(strings.NewReader(in), func([]byte) { lines++ }, func() { dropped++ }); err != nil {
			t.Fatal(err)
		}
		if lines != 1 || dropped != 1 {
			t.Errorf("lines = %d, dropped = %d", lines, dropped)
		}
	})
}

// picturePNG is a picture of that width, as PNG.
func picturePNG(t *testing.T, name string, width int) chat.Image {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, 10))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return chat.Image{Picture: chat.Picture{Name: name, Width: width, Height: 10}, Type: "image/png", Data: b.Bytes()}
}

// TestPiImages gives images to the installed Pi and the provider of testdata,
// which says what reached it. It only runs on request: NXY_PI_TREE=1.
func TestPiImages(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := filepath.Abs(filepath.Join("testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	start := func(t *testing.T, model string) *client {
		t.Helper()
		s, err := Open(Options{
			Dir: t.TempDir(), Model: model,
			Env:  []string{"PI_CODING_AGENT_DIR=" + t.TempDir(), "PI_OFFLINE=1"},
			argv: append(install.Argv(), "--extension", provider),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return &client{t: t, s: s}
	}
	until := func(t *testing.T, c *client, match func(chat.Event) bool) {
		t.Helper()
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				if match(e) {
					return
				}
			case <-timeout:
				t.Fatalf("no event: %+v", c.events)
			}
		}
	}
	// answered waits for the end of the turn and checks the message and what the
	// model says it got.
	answered := func(t *testing.T, c *client, text, got string, images ...chat.Image) {
		t.Helper()
		until(t, c, ofType(chat.TurnEnded))
		var pictures []chat.Picture
		for _, i := range images {
			pictures = append(pictures, i.Picture)
		}
		users := c.said()
		if last := users[len(users)-1]; last.Text != text || !reflect.DeepEqual(last.Images, pictures) {
			t.Errorf("message = %q %+v", last.Text, last.Images)
		}
		if reply := c.chat.LastReply(); reply != got {
			t.Errorf("reply = %q, want %q", reply, got)
		}
	}
	var animated bytes.Buffer
	if err := gif.Encode(&animated, image.NewPaletted(image.Rect(0, 0, 5, 10), color.Palette{color.Black}), nil); err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(animated.Bytes()[6:]) != 5 {
		t.Fatal("not a GIF of 5")
	}
	first := picturePNG(t, "uno.png", 3)
	second := chat.Image{Picture: chat.Picture{Name: "dos.gif", Width: 5, Height: 10}, Type: "image/gif", Data: animated.Bytes()}

	t.Run("several, in order, at rest and during a turn", func(t *testing.T) {
		c := start(t, "prueba/ojos")
		const text = "mirá [imagen 1] y [imagen 2]"
		if err := c.s.Send(text, first, second); err != nil {
			t.Fatal(err)
		}
		answered(t, c, text, "imágenes: image/png 3, image/gif 5.", first, second)

		c.send("despacio")
		until(t, c, ofType(chat.TurnStarted))
		if err := c.s.SendLater(text, second, first); err != nil {
			t.Fatal(err)
		}
		answered(t, c, text, "imágenes: image/gif 5, image/png 3.", second, first)
	})

	t.Run("the note of Pi when it shrinks one is left out", func(t *testing.T) {
		c := start(t, "prueba/ojos")
		wide := picturePNG(t, "ancha.png", 2400)
		if err := c.s.Send("[imagen 1]", wide); err != nil {
			t.Fatal(err)
		}
		answered(t, c, "[imagen 1]", "imágenes: image/png 2000.", wide)
	})

	t.Run("a model that does not see them", func(t *testing.T) {
		c := start(t, "prueba/prueba")
		if err := c.s.Send("[imagen 1]", first); !errors.Is(err, ErrNoImages) {
			t.Fatalf("Send = %v, want ErrNoImages", err)
		}
	})
}
