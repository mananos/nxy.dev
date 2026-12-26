package shell

import (
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// times are those of the loop.
type times struct {
	tick  *time.Ticker // looks at the size of the terminal
	every time.Duration
	light *time.Ticker // only while something moves
	// escape ends the wait for the rest of a key, due is when what changed is
	// drawn, and settled when a new size is drawn once more
	escape, due, settled <-chan time.Time
}

// set starts and stops the light, and looks at the size as often as needed.
func (t *times) set(moving, timing bool) {
	switch {
	case moving && t.light == nil:
		t.light = time.NewTicker(lightEvery)
	case !moving && t.light != nil:
		t.light.Stop()
		t.light = nil
	}
	wanted := restEvery
	if timing {
		wanted = sizeEvery
	}
	if wanted != t.every {
		t.every = wanted
		t.tick.Reset(wanted)
	}
}

func (t *times) stop() {
	t.tick.Stop()
	if t.light != nil {
		t.light.Stop()
	}
}

// loop takes what happens, one thing at a time, and draws what it changes, until
// the person leaves or the shell is over.
func (s *shell) loop() error {
	t := &times{tick: time.NewTicker(restEvery), every: restEvery}
	defer t.stop()
	for {
		t.set(s.animates(), s.timing())
		switch was := s.next(t); {
		case was == goAway:
			return nil
		case was == unchanged:
		case s.fatal != nil:
			return nil // leaving says it
		default:
			s.follows(was == drawAtOnce)
			if err := s.draw(t, was == drawAtOnce); err != nil {
				return err
			}
		}
	}
}

// next waits for what happens next and takes it.
func (s *shell) next(t *times) outcome {
	var beat <-chan time.Time
	if t.light != nil {
		beat = t.light.C
	}
	select {
	case <-s.ctx.Done():
		return goAway
	case b, ok := <-s.Screen.Input():
		if !ok {
			return goAway
		}
		return s.typed(t, b)
	case <-t.escape:
		t.escape = nil
		if s.press(s.keys.Flush()) {
			return goAway
		}
		return drawAtOnce
	case r, ok := <-s.feed.records:
		s.record(r, ok)
	case f := <-s.backs:
		return f(s)
	case <-t.tick.C:
		if s.measure() {
			t.settled = time.After(settledAfter)
		} else if !s.timing() {
			return unchanged
		}
	case <-t.settled:
		t.settled = nil
		s.painter.Invalidate()
	case <-beat:
	case <-t.due:
		t.due = nil
	}
	return redraw
}

// typed takes what was read of the terminal.
func (s *shell) typed(t *times, b []byte) outcome {
	s.pics.drag.read(time.Now())
	keys := s.keys.Feed(b)
	if s.press(keys) {
		return goAway
	}
	t.escape = nil
	if s.keys.Pending() {
		t.escape = time.After(input.EscWait)
	}
	if len(keys) == 0 {
		return redraw
	}
	return drawAtOnce
}

// follows does what follows from what happened; keyed, it was a key.
func (s *shell) follows(keyed bool) {
	s.settle()
	s.nextQuestion()
	if s.asks.current != nil { // a question that arrives closes the memory
		s.closeMemory()
	}
	s.dispatch()
	s.msgs.land(s.chat)
	s.readName()
	if keyed {
		s.alerts.touched = time.Now()
	}
	s.notify()
	s.notice.hush(s.chat) // before what it goes by changes again
}

// draw draws the screen, now or once a frame is over since the last one.
func (s *shell) draw(t *times, now bool) error {
	if !now {
		if t.due != nil {
			return nil
		}
		if left := frameEvery - time.Since(s.painted); left > 0 {
			t.due = time.After(left)
			return nil
		}
	}
	if err := s.paint(); err != nil {
		return err
	}
	t.due = nil
	if s.pace.behind { // the rest of the text goes on the next frames
		t.due = time.After(frameEvery)
	}
	return nil
}
