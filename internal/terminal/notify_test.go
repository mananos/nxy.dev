package terminal

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// fakeWindow writes down what is asked of the window.
type fakeWindow struct{ asked *strings.Builder }

func (f fakeWindow) keep()             { f.asked.WriteString("keep;") }
func (f fakeWindow) set(title string)  { f.asked.WriteString("set " + title + ";") }
func (f fakeWindow) back()             { f.asked.WriteString("back;") }
func (f fakeWindow) chime(tone string) { f.asked.WriteString("chime " + tone + ";") }

// titleHelper follows the title across a lend and a close of a real terminal.
func titleHelper() error {
	t, err := Open(os.Stdin, os.Stdout)
	if err != nil {
		return err
	}
	var asked strings.Builder
	t.control, t.window = &asked, fakeWindow{&asked}
	t.Title("uno")
	if err := t.Lend(func() {
		t.Title("no")
		t.Chime("soft")
		asked.WriteString("lent;")
	}); err != nil {
		return err
	}
	t.Title("dos")
	if err := t.Close(); err != nil {
		return err
	}
	t.Title("no")
	t.Chime("soft")
	want := "keep;set uno;back;" + pasteOff + "lent;" + pasteOn + "keep;set dos;back;" + pasteOff
	if got := asked.String(); got != want {
		return fmt.Errorf("asked %q, want %q", got, want)
	}
	fmt.Print("title=ok;\r\n")
	return nil
}

func TestTitle(t *testing.T) {
	t.Run("without control characters, the one before kept once", func(t *testing.T) {
		var asked strings.Builder
		term := &Terminal{window: fakeWindow{&asked}, lease: &reading{}}
		term.Title("a\x1b]0;x\a b\r\n\u009bc\x7f")
		term.Title("otro")
		term.Chime("low")
		if want := "keep;set a]0;x bc;set otro;chime low;"; asked.String() != want {
			t.Fatalf("asked %q, want %q", asked.String(), want)
		}
	})

	t.Run("nothing while lent or closed", func(t *testing.T) {
		var asked strings.Builder
		term := &Terminal{window: fakeWindow{&asked}}
		term.Title("x")
		term.Chime("low")
		if asked.Len() != 0 {
			t.Fatalf("asked %q", asked.String())
		}
	})

	t.Run("given back on lending and closing", func(t *testing.T) {
		s := start(t, "title")
		expect(t, s, "title=ok;")
		exits(t, s)
	})
}
