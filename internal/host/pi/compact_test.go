package pi

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestCompact(t *testing.T) {
	// said opens a session with one message answered.
	said := func(t *testing.T) *client {
		c := open(t, Options{})
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		return c
	}
	notices := func(c *client) (n int) {
		for _, it := range c.chat.Items {
			if it.Kind == chat.KindNotice {
				n++
			}
		}
		return n
	}

	t.Run("it sums up with what was asked to keep", func(t *testing.T) {
		c := said(t)
		if err := c.s.Compact("los nombres"); err != nil {
			t.Fatal(err)
		}
		c.until(ofType(chat.Compacted))
		last := c.chat.Items[len(c.chat.Items)-1]
		if c.chat.Compacting || last.Kind != chat.KindCompacted || last.Text != "resumen" {
			t.Errorf("chat = %+v", c.chat)
		}
		var asked []string
		for _, e := range c.received() {
			if e.Type == "compact" {
				asked = append(asked, e.CustomInstructions)
			}
		}
		if !reflect.DeepEqual(asked, []string{"los nombres"}) {
			t.Errorf("compact = %q", asked)
		}
	})

	t.Run("a no comes back with its reason and leaves no notice", func(t *testing.T) {
		c := said(t)
		err := c.s.Compact("nada")
		if err == nil || !strings.Contains(err.Error(), "Nothing to compact") {
			t.Fatalf("err = %v", err)
		}
		c.until(ofType(chat.Compacted))
		c.send("sigue")
		c.until(ofType(chat.TurnEnded))
		if n := notices(c); n != 0 || c.chat.Compacting {
			t.Errorf("notices = %d, chat = %+v", n, c.chat)
		}
	})

	t.Run("a stop cuts it, with no turn", func(t *testing.T) {
		c := said(t)
		done := make(chan error, 1)
		go func() { done <- c.s.Compact("frenado") }()
		c.until(ofType(chat.Compacting))
		if queued := c.s.Stop(); len(queued.Steering)+len(queued.FollowUp) != 0 {
			t.Errorf("queued = %+v", queued)
		}
		if err := <-done; !errors.Is(err, ErrStopped) {
			t.Errorf("err = %v", err)
		}
		c.until(ofType(chat.Compacted))
		if n := notices(c); n != 0 || c.chat.Compacting {
			t.Errorf("notices = %d, chat = %+v", n, c.chat)
		}
	})

	t.Run("with a turn going on it refuses", func(t *testing.T) {
		c := open(t, Options{})
		c.send("largo")
		if err := c.s.Compact(""); err == nil {
			t.Fatal("it ran")
		}
		for _, e := range c.received() {
			if e.Type == "compact" {
				t.Error("Pi was told to compact")
			}
		}
	})
}
