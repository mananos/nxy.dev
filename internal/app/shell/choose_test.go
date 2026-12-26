package shell

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

type choice struct {
	t      *testing.T
	screen *screen
	done   chan int
}

const chooseText = "Una pregunta bastante larga para que en una ventana angosta se corte por palabras y siga en otro renglon hasta el final"

var chooseOptions = []string{"Si, cargarlas", "No, abrir sin eso", "Ahora no"}

func choose(t *testing.T, cols, rows int, guard time.Duration) *choice {
	t.Helper()
	c := &choice{t: t, screen: &screen{input: make(chan []byte), cols: cols, rows: rows}, done: make(chan int, 1)}
	text := [][]canvas.Cell{canvas.Cells("¿Confias?", canvas.Style{Bold: true}), nil, canvas.Cells(chooseText, canvas.Style{})}
	for _, name := range []string{"uno", "dos", "tres", "cuatro"} {
		text = append(text, canvas.Cells("· "+name, canvas.Style{}))
	}
	go func() {
		n, err := Choose(context.Background(), Choosing{Screen: c.screen, Words: words.New("es"), Text: text,
			Options: chooseOptions, Marked: 2, EscKeys: "Esc salir", Guard: guard})
		if err != nil {
			t.Error(err)
		}
		c.done <- n
	}()
	c.sees("› Ahora no")
	return c
}

func (c *choice) sees(want string) {
	c.t.Helper()
	for end := time.Now().Add(wait); !strings.Contains(c.screen.visible(), want); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			c.t.Fatalf("not seen: %q\n%s", want, c.screen.visible())
		}
	}
}

func (c *choice) send(keys string) {
	c.t.Helper()
	select {
	case c.screen.input <- []byte(keys):
	case <-time.After(wait):
		c.t.Fatal("the keys are not read")
	}
}

func (c *choice) chose(want int) {
	c.t.Helper()
	select {
	case got := <-c.done:
		if got != want {
			c.t.Errorf("chose %d, want %d", got, want)
		}
	case <-time.After(wait):
		c.t.Fatalf("still asking:\n%s", c.screen.visible())
	}
}

func (c *choice) resize(cols, rows int) {
	c.screen.mu.Lock()
	defer c.screen.mu.Unlock()
	c.screen.cols, c.screen.rows, c.screen.shown = cols, rows, nil
}

// dogRows are how many rows are seen of the dog that is seen the most, and of
// how many.
func (c *choice) dogRows() (seen, of int) {
	visible := c.screen.visible()
	for _, dog := range render.Dogs(false) {
		found, rows := 0, dogText(dog)
		for _, row := range rows {
			if strings.Contains(visible, row) {
				found++
			}
		}
		if of == 0 || found*of > seen*len(rows) {
			seen, of = found, len(rows)
		}
	}
	return seen, of
}

// dogText are the rows of a dog that are long enough to be told apart.
func dogText(dog [][]canvas.Cell) []string {
	var out []string
	for _, r := range dog {
		row := ""
		for _, cell := range r {
			row += cell.Text
		}
		if row = strings.TrimSpace(row); len([]rune(row)) >= 6 {
			out = append(out, row)
		}
	}
	return out
}

// whole reports whether all of the text is seen, however it was wrapped.
func (c *choice) whole() bool {
	var seen []string
	for _, row := range strings.Split(c.screen.visible(), "\n") {
		seen = append(seen, strings.Fields(row)...)
	}
	text := " " + strings.Join(seen, " ") + " "
	for _, w := range strings.Fields(chooseText + " uno dos tres cuatro") {
		if !strings.Contains(text, " "+w+" ") {
			return false
		}
	}
	return true
}

func TestChoose(t *testing.T) {
	const up, down = "\x1b[A", "\x1b[B"

	t.Run("arrows and Enter", func(t *testing.T) {
		c := choose(t, 100, 30, -1)
		c.send(up)
		c.sees("› No, abrir sin eso")
		c.send(up)
		c.send(up) // there is none over the first
		c.sees("› Si, cargarlas")
		c.send(down)
		c.send(up)
		c.send("\r")
		c.chose(0)
		if got := c.screen.visible(); strings.Contains(got, "Ahora no") {
			t.Errorf("the screen was not given back:\n%s", got)
		}
	})

	t.Run("Esc, Ctrl+C and a closed input", func(t *testing.T) {
		c := choose(t, 100, 30, -1)
		c.send("\x1b")
		c.chose(ChoseEsc)
		c = choose(t, 100, 30, -1)
		c.send("\x03")
		c.chose(ChoseToLeave)
		c = choose(t, 100, 30, -1)
		close(c.screen.input)
		c.chose(ChoseToLeave)
	})

	t.Run("other keys do nothing", func(t *testing.T) {
		c := choose(t, 100, 30, -1)
		before := c.screen.visible()
		c.send("sny 123\t")
		c.send("\x1b[200~pegado\r\x1b[201~")
		if got := c.screen.visible(); got != before {
			t.Errorf("the screen changed:\n%s", got)
		}
		c.send("\r")
		c.chose(2)
	})

	t.Run("Enter that was on its way is not taken", func(t *testing.T) {
		c := choose(t, 100, 30, 300*time.Millisecond)
		c.send(up)
		c.send("\r")
		time.Sleep(600 * time.Millisecond)
		if !strings.Contains(c.screen.visible(), "› Ahora no") || len(c.done) > 0 {
			t.Fatalf("a key was taken:\n%s", c.screen.visible())
		}
		c.send("\r")
		c.chose(2)
	})

	t.Run("it follows the size of the window", func(t *testing.T) {
		c := choose(t, 150, 45, -1)
		keys := []string{"↑↓ elegir", "Enter confirmar", "Esc salir"}
		check := func(dog, whole bool) {
			t.Helper()
			for _, want := range append(slices.Clone(chooseOptions), keys...) {
				c.sees(want)
			}
			seen, of := c.dogRows()
			if of == 0 || dog && seen != of || !dog && seen != 0 {
				t.Errorf("%d of %d rows of the dog:\n%s", seen, of, c.screen.visible())
			}
			if whole && !c.whole() {
				t.Errorf("the text is cut:\n%s", c.screen.visible())
			}
		}
		check(true, true)
		for _, size := range [][2]int{{60, 40}, {150, 14}, {48, 30}} {
			c.resize(size[0], size[1])
			c.sees("Ahora no")
			check(false, true)
		}
		c.resize(150, 45)
		c.sees(dogText(render.Dogs(false)[0])[0])
		c.sees("Esc salir")
		check(true, true)

		// what does not fit is gone through, with the options in sight
		c.resize(60, 12)
		c.sees("sin mostrar")
		check(false, false)
		if strings.Contains(c.screen.visible(), "cuatro") {
			t.Fatalf("it all fits:\n%s", c.screen.visible())
		}
		for range 6 {
			c.send("\x1b[6~")
		}
		c.sees("cuatro")
		check(false, false)
		for range 6 {
			c.send("\x1b[5~")
		}
		c.sees("¿Confias?")
		c.send("\x1b")
		c.chose(ChoseEsc)
	})
}
