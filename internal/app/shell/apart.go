package shell

import (
	"context"
	"fmt"
	"runtime/debug"
	"time"
)

// What may take long, and what waits for a time, runs apart. It does not touch
// the shell: it gives the loop functions that do, which the loop runs one at a
// time, as they come.

// outcome is what the loop does after a function that came back.
type outcome int

const (
	redraw     outcome = iota // draw what changed, when its time comes
	unchanged                 // nothing changed: nothing to do
	drawAtOnce                // draw as after a key
	goAway                    // the person leaves
)

// comeBack gives the loop a function to run, and returns once the loop has taken
// it, or is gone.
type comeBack func(func(*shell) outcome)

// drawn is f for the loop, which then draws what it changed.
func drawn(f func(*shell)) func(*shell) outcome {
	return func(s *shell) outcome {
		f(s)
		return redraw
	}
}

// aside runs run apart, which must not name the shell: it comes back to it
// through back, as many times as it needs, and in that order. Its context ends
// when the shell does. A panic there goes on in the loop, so that the terminal is
// left as it was.
func (s *shell) aside(run func(ctx context.Context, back comeBack)) {
	ctx, backs := s.ctx, s.backs
	back := comeBack(func(f func(*shell) outcome) {
		select {
		case backs <- f:
		case <-ctx.Done():
		}
	})
	go func() {
		defer func() {
			if p := recover(); p != nil {
				raised := fmt.Sprintf("%v\n\n%s", p, debug.Stack())
				back(func(*shell) outcome { panic(raised) })
			}
		}()
		run(ctx, back)
	}()
}

// after has the loop run then once d passed, unless it is called off before with
// what it returns, which only the loop calls.
func (s *shell) after(d time.Duration, then func(*shell) outcome) (off context.CancelFunc) {
	called, off := context.WithCancel(s.ctx)
	s.aside(func(_ context.Context, back comeBack) {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-called.Done():
			return
		}
		back(func(s *shell) outcome {
			// it may have been called off while it waited to be taken
			if called.Err() != nil {
				return unchanged
			}
			off()
			return then(s)
		})
	})
	return off
}

// callOff calls off the wait kept in off, if any.
func callOff(off *context.CancelFunc) {
	if *off != nil {
		(*off)()
		*off = nil
	}
}
