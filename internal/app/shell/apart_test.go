package shell

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// looped is a shell with what it takes to run things apart; the test is its loop.
func looped(t *testing.T) (*shell, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &shell{ctx: ctx, backs: make(chan func(*shell) outcome)}, cancel
}

// turn runs what comes back next.
func turn(t *testing.T, s *shell) outcome {
	t.Helper()
	select {
	case f := <-s.backs:
		return f(s)
	case <-time.After(wait):
		t.Fatal("nothing came back")
		return unchanged
	}
}

// noted is a function for the loop that writes text down.
func noted(text string, was outcome) func(*shell) outcome {
	return func(s *shell) outcome {
		s.before += text
		return was
	}
}

func closed(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(wait):
		t.Fatal(what)
	}
}

// calledOff runs what still comes back for a while: none of it may ask to be drawn.
func calledOff(t *testing.T, s *shell) {
	t.Helper()
	for {
		select {
		case f := <-s.backs:
			if was := f(s); was != unchanged {
				t.Errorf("a wait called off asks for %v", was)
			}
		case <-time.After(50 * time.Millisecond):
			return
		}
	}
}

func TestApart(t *testing.T) {
	t.Run("it comes back in order, more than once", func(t *testing.T) {
		s, _ := looped(t)
		s.aside(func(_ context.Context, back comeBack) {
			back(noted("a", redraw))
			back(noted("b", unchanged))
			back(noted("c", drawAtOnce))
		})
		for i, want := range []outcome{redraw, unchanged, drawAtOnce} {
			if got := turn(t, s); got != want {
				t.Errorf("return %d asks for %v, not %v", i, got, want)
			}
		}
		if s.before != "abc" {
			t.Errorf("ran %q", s.before)
		}
	})

	t.Run("a wait runs once it is over", func(t *testing.T) {
		s, _ := looped(t)
		s.after(time.Millisecond, noted("a", redraw))
		if got := turn(t, s); got != redraw || s.before != "a" {
			t.Errorf("%v, ran %q", got, s.before)
		}
	})

	t.Run("a wait called off does not run", func(t *testing.T) {
		s, _ := looped(t)
		s.after(time.Hour, noted("a", redraw))()
		off := s.after(0, noted("b", redraw))
		time.Sleep(20 * time.Millisecond) // it is over, and waits to be taken
		off()
		calledOff(t, s)
		if s.before != "" {
			t.Errorf("ran %q", s.before)
		}
	})

	t.Run("a panic goes on in the loop", func(t *testing.T) {
		s, _ := looped(t)
		s.aside(func(context.Context, comeBack) { panic("boom") })
		defer func() {
			if p := recover(); p == nil || !strings.Contains(fmt.Sprint(p), "boom") {
				t.Errorf("recovered %v", p)
			}
		}()
		turn(t, s)
	})

	t.Run("on leaving nobody is left waiting", func(t *testing.T) {
		s, cancel := looped(t)
		done, broken := make(chan struct{}), make(chan struct{})
		s.aside(func(_ context.Context, back comeBack) {
			defer close(done)
			back(noted("a", redraw))
			back(noted("b", redraw))
		})
		s.aside(func(context.Context, comeBack) {
			defer close(broken)
			panic("boom")
		})
		cancel()
		closed(t, done, "what did not come back is stuck")
		closed(t, broken, "a panic is stuck")
	})

	t.Run("a request starts once the one before was taken", func(t *testing.T) {
		s, _ := looped(t)
		s.changing = 2
		second := make(chan struct{})
		s.apart(func() change { return change{} })
		s.apart(func() change {
			close(second)
			return change{}
		})
		select {
		case <-second:
			t.Fatal("it did not wait")
		case <-time.After(50 * time.Millisecond):
		}
		turn(t, s)
		closed(t, second, "it never started")
		turn(t, s)
		if s.changing != 0 {
			t.Errorf("%d changes left", s.changing)
		}
	})
}
