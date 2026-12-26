package shell

import (
	"cmp"
	"context"
	"errors"
	"io"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Choosing is a question that takes the whole screen, before or without a
// conversation.
type Choosing struct {
	Screen Screen
	Words  *words.Words
	// NoColor and Color256 are as in Config.
	NoColor, Color256 bool
	Text              [][]canvas.Cell // as render.Question takes it
	Options           []string
	Marked            int    // the option it comes with, from 0
	EscKeys           string // what Esc does, as a row of keys takes it
	// Guard is how long it does not take keys; 0 for the usual time, less for
	// none.
	Guard time.Duration
}

// What Choose gives when no option was chosen.
const (
	ChoseEsc     = -1 // Esc
	ChoseToLeave = -2 // Ctrl+C, or the terminal is gone
)

// Choose shows the question on the full screen, following the size of the
// window, until an option is chosen, and returns it from 0. The screen is as it
// was once it returns.
func Choose(ctx context.Context, c Choosing) (chosen int, err error) {
	c.Guard = cmp.Or(c.Guard, askGuard)
	if err := c.Screen.Full(true); err != nil {
		return ChoseToLeave, errors.Join(err, c.Screen.Full(false))
	}
	defer func() { err = errors.Join(err, c.Screen.Full(false)) }()

	h := newChooser(c)
	if err := h.paint(); err != nil {
		return ChoseToLeave, err
	}
	h.since = time.Now() // now it is seen
	look := time.NewTicker(sizeEvery)
	defer look.Stop()
	for {
		pressed, gone := h.read(ctx, look.C)
		if gone {
			return ChoseToLeave, nil
		}
		for _, k := range pressed {
			if chosen, done := h.press(k); done {
				return chosen, nil
			}
		}
		if err := h.paint(); err != nil {
			return ChoseToLeave, err
		}
	}
}

// chooser is a question of Choose while it is on the screen.
type chooser struct {
	Choosing
	q      render.Question
	frame  canvas.Frame
	keys   input.Decoder
	escape <-chan time.Time // the end of the wait for the rest of a key
	since  time.Time        // when it was seen, or a key was last ignored
}

func newChooser(c Choosing) *chooser {
	h := &chooser{
		Choosing: c,
		q:        render.Question{Words: c.Words, NoColor: c.NoColor, Text: c.Text, Options: c.Options, Chosen: c.Marked, EscKeys: c.EscKeys},
		frame:    canvas.Frame{Level: canvas.TrueColor},
	}
	switch {
	case c.NoColor:
		h.frame.Level = canvas.NoColor
	case c.Color256:
		h.frame.Level = canvas.Color256
	}
	return h
}

// paint draws the question by the size the terminal has now.
func (h *chooser) paint() error {
	cols, rows := terminalSize(h.Screen)
	if out := h.frame.Paint(h.q.Rows(cols, rows), cols, rows, -1, 0); out != "" {
		_, err := io.WriteString(h.Screen, out)
		return err
	}
	return nil
}

// read waits for what comes next and gives its keys, none if it is time to look
// at the size; gone, the question is not to be answered any more.
func (h *chooser) read(ctx context.Context, look <-chan time.Time) (pressed []input.Key, gone bool) {
	select {
	case <-ctx.Done():
		return nil, true
	case b, ok := <-h.Screen.Input():
		if !ok {
			return nil, true
		}
		pressed = h.keys.Feed(b)
		h.escape = nil
		if h.keys.Pending() {
			h.escape = time.After(input.EscWait)
		}
	case <-h.escape:
		h.escape = nil
		pressed = h.keys.Flush()
	case <-look:
	}
	return pressed, false
}

// press applies a key, and reports whether it ends the question and with what.
func (h *chooser) press(k input.Key) (chosen int, done bool) {
	switch k.Kind {
	case input.WheelUp:
		h.q.Scroll(0, -wheelRows)
		return 0, false
	case input.WheelDown:
		h.q.Scroll(0, wheelRows)
		return 0, false
	case input.MousePress, input.MouseDrag, input.MouseRelease, input.RightPress, input.MiddlePress:
		return 0, false
	case input.CtrlC:
		return ChoseToLeave, true
	}
	if time.Since(h.since) < h.Guard {
		h.since = time.Now() // what was being typed goes nowhere
		return 0, false
	}
	switch k.Kind {
	case input.Up:
		h.q.Chosen = max(h.q.Chosen-1, 0)
	case input.Down:
		h.q.Chosen = min(h.q.Chosen+1, len(h.Options)-1)
	case input.PageUp:
		h.q.Scroll(-1, 0)
	case input.PageDown:
		h.q.Scroll(1, 0)
	case input.Enter:
		return h.q.Chosen, true
	case input.Esc:
		return ChoseEsc, true
	}
	return 0, false
}
