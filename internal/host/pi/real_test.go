package pi

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// realWait is how long a real model has to get to what is waited for.
const realWait = 3 * time.Minute

// TestRealPi talks to the installed Pi and spends tokens, so it only runs on
// request: NXY_PI_REAL=1, with the model in NXY_PI_REAL_MODEL.
func TestRealPi(t *testing.T) {
	if os.Getenv("NXY_PI_REAL") != "1" {
		t.Skip("sólo con NXY_PI_REAL=1 y NXY_PI_REAL_MODEL")
	}
	model := os.Getenv("NXY_PI_REAL_MODEL")
	if model == "" {
		t.Fatal("falta NXY_PI_REAL_MODEL")
	}
	s, err := Open(Options{Dir: t.TempDir(), Model: model})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() }) // runs before the folder is removed
	c := &client{t: t, s: s}

	// The answer arrives in pieces.
	c.send("La palabra clave de esta charla es ZAFIRO. Recordala y contá en unas cinco oraciones cómo se forma un arcoíris, sin usar herramientas.")
	c.live(chat.TurnEnded)
	deltas := 0
	for _, e := range c.events {
		if e.Type == chat.Text && e.Delta != "" {
			deltas++
		}
	}
	if c.chat.Turn.Result != chat.Done || deltas < 2 {
		t.Fatalf("turn = %+v with %d pieces of text, want done and several", c.chat.Turn, deltas)
	}

	// A long command is stopped while it runs.
	c.send("Corré con la herramienta de shell exactamente `sleep 120` y esperá a que termine.")
	c.live(chat.ToolStarted)
	time.Sleep(2 * time.Second) // for the command to be really running
	began := time.Now()
	s.Stop()
	took := time.Since(began)
	t.Logf("Stop tardó %s", took)
	if took > stopGrace+closeGrace+time.Second {
		t.Errorf("Stop took %s", took)
	}
	c.live(chat.TurnEnded)
	if c.chat.Turn.Result != chat.Stopped {
		t.Fatalf("turn = %+v, want stopped", c.chat.Turn)
	}

	// The conversation goes on and keeps its context.
	c.send("¿Cuál era la palabra clave? Contestá sólo con la palabra, sin usar herramientas.")
	c.live(chat.TurnEnded)
	var answer strings.Builder
	for _, it := range c.chat.Items[c.chat.Turn.Start:] {
		if it.Kind == chat.KindText {
			answer.WriteString(it.Text)
		}
	}
	if c.chat.Turn.Result != chat.Done || !strings.Contains(strings.ToUpper(answer.String()), "ZAFIRO") {
		t.Fatalf("turn = %+v, answer %q, want ZAFIRO", c.chat.Turn, answer.String())
	}
}

// live applies events up to the first of that type, printing what a screen
// would show as it arrives. A turn that ends before it fails the test.
func (c *client) live(want chat.Type) {
	c.t.Helper()
	timeout := time.After(realWait)
	for {
		select {
		case e, ok := <-c.s.Events():
			if !ok {
				c.t.Fatalf("events closed: %+v", c.events)
			}
			c.events = append(c.events, e)
			c.chat.Apply(e)
			switch e.Type {
			case chat.Text:
				fmt.Print(e.Delta)
			case chat.ToolStarted:
				fmt.Printf("\n[%s %s]\n", e.Tool, e.Input)
			case chat.TurnEnded:
				fmt.Printf("\n[%s %s]\n", e.Result, e.Text)
			}
			switch e.Type {
			case want:
				return
			case chat.TurnEnded:
				c.t.Fatalf("the turn ended before %s: %+v", want, c.chat.Turn)
			}
		case <-timeout:
			c.t.Fatalf("no %s: %+v", want, c.events)
		}
	}
}
