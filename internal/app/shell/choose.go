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

	q := &render.Question{Words: c.Words, NoColor: c.NoColor, Text: c.Text, Options: c.Options, Chosen: c.Marked, EscKeys: c.EscKeys}
	frame := canvas.Frame{Level: canvas.TrueColor}
	switch {
	case c.NoColor:
		frame.Level = canvas.NoColor
	case c.Color256:
		frame.Level = canvas.Color256
	}
	paint := func() error {
		cols, rows, err := c.Screen.Size()
		if err != nil || cols <= 0 || rows <= 0 {
			cols, rows = 80, 24
		}
		if out := frame.Paint(q.Rows(cols, rows), cols, rows, -1, 0); out != "" {
			_, err := io.WriteString(c.Screen, out)
			return err
		}
		return nil
	}
	if err := paint(); err != nil {
		return ChoseToLeave, err
	}

	var keys input.Decoder
	var escape <-chan time.Time // the end of the wait for the rest of a key
	since := time.Now()         // when it was seen, or a key was last ignored
	look := time.NewTicker(sizeEvery)
	defer look.Stop()
	for {
		var pressed []input.Key
		select {
		case <-ctx.Done():
			return ChoseToLeave, nil
		case b, ok := <-c.Screen.Input():
			if !ok {
				return ChoseToLeave, nil
			}
			pressed = keys.Feed(b)
			escape = nil
			if keys.Pending() {
				escape = time.After(input.EscWait)
			}
		case <-escape:
			escape = nil
			pressed = keys.Flush()
		case <-look.C:
		}
		for _, k := range pressed {
			switch k.Kind {
			case input.WheelUp:
				q.Scroll(0, -wheelRows)
				continue
			case input.WheelDown:
				q.Scroll(0, wheelRows)
				continue
			case input.MousePress, input.MouseDrag, input.MouseRelease, input.RightPress, input.MiddlePress:
				continue
			case input.CtrlC:
				return ChoseToLeave, nil
			}
			if time.Since(since) < c.Guard {
				since = time.Now() // what was being typed goes nowhere
				continue
			}
			switch k.Kind {
			case input.Up:
				q.Chosen = max(q.Chosen-1, 0)
			case input.Down:
				q.Chosen = min(q.Chosen+1, len(c.Options)-1)
			case input.PageUp:
				q.Scroll(-1, 0)
			case input.PageDown:
				q.Scroll(1, 0)
			case input.Enter:
				return q.Chosen, nil
			case input.Esc:
				return ChoseEsc, nil
			}
		}
		if err := paint(); err != nil {
			return ChoseToLeave, err
		}
	}
}
