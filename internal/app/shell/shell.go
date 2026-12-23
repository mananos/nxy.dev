package shell

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// sizeEvery is how often the size of the terminal is looked at.
const sizeEvery = 100 * time.Millisecond

const unsavedNotice = "La charla ya no se guarda: salí y volvé a abrirla."

// Config is what the shell runs with.
type Config struct {
	Screen  Screen
	Chat    Chat
	NoAsk   bool // tools run without asking
	NoColor bool // NO_COLOR was asked for
	// Guard is how long a new question does not take keys; 0 for the usual
	// time, less for none.
	Guard time.Duration
}

// message is one given to Send, which has not returned yet.
type message struct {
	text    string
	items   int  // of the conversation when it was given
	stopped bool // a stop was asked for afterwards
}

// shell is the state of Run. Only its loop touches it: what may take long runs
// apart and comes back through a channel.
type shell struct {
	Config
	chat    chat.Chat
	box     input.Box
	keys    input.Decoder
	painter render.Painter
	hint    string // of the last failure

	cols, rows int

	ask      *asking         // the question that takes the keys, if any
	answered map[string]bool // questions answered here
	refused  chan error      // an Answer that failed
	gone     <-chan struct{} // closed once Run returns

	// the messages go one at a time, so that they arrive in order
	waiting []string
	sending *message
	sent    chan error // what Send returned

	stopping bool
	held     []string          // what waited here when the stop was asked for
	stops    chan chat.Pending // what Stop returned
	stopped  *chat.Pending     // the same, once taken

	leaving <-chan time.Time // not nil after a first Ctrl+C, while it counts
}

// Run shows the conversation and takes what is typed until the person leaves,
// the terminal is gone or ctx is cancelled. It closes neither the screen nor the
// conversation, and it returns even if the engine does not answer: closing the
// conversation is what releases what was left waiting for it.
func Run(ctx context.Context, c Config) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if c.Guard == 0 {
		c.Guard = askGuard
	}
	s := &shell{Config: c, sent: make(chan error, 1), stops: make(chan chat.Pending, 1),
		refused: make(chan error), gone: ctx.Done()}
	s.painter.NoColor = c.NoColor
	snapshot, last := c.Chat.Snapshot()
	s.chat = snapshot
	records := c.Chat.Follow(ctx, last)
	tick := time.NewTicker(sizeEvery)
	defer tick.Stop()
	var escape <-chan time.Time // the end of the wait for the rest of a key

	s.measure()
	s.nextQuestion()
	if err := s.paint(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return s.leave()
		case b, ok := <-c.Screen.Input():
			if !ok || s.press(s.keys.Feed(b)) {
				return s.leave()
			}
			escape = nil
			if s.keys.Pending() {
				escape = time.After(input.EscWait)
			}
		case <-escape:
			escape = nil
			if s.press(s.keys.Flush()) {
				return s.leave()
			}
		case r, ok := <-records:
			if !ok {
				records = nil
				s.unsaved()
				break
			}
			if r.Event != nil {
				s.chat.Apply(*r.Event)
				if r.Event.Type == chat.Question {
					s.reasked(r.Event.ID)
				}
			}
		case err := <-s.sent:
			s.delivered(err)
		case err := <-s.refused:
			s.hint = failure(err)
		case queued := <-s.stops:
			s.stopped = &queued
		case <-s.leaving:
			s.leaving = nil
		case <-tick.C:
			if !s.measure() {
				continue
			}
		}
		s.settle()
		s.nextQuestion()
		s.dispatch()
		if err := s.paint(); err != nil {
			return err
		}
	}
}

// dispatch gives the engine the next message, if none is on its way.
func (s *shell) dispatch() {
	if s.stopping || s.sending != nil || len(s.waiting) == 0 {
		return
	}
	m := &message{text: s.waiting[0], items: len(s.chat.Items)}
	s.waiting, s.sending = s.waiting[1:], m
	go func() { s.sent <- s.Chat.Send(m.text) }()
}

// delivered takes what Send returned. A message that did not get there goes back
// to the box, with the ones behind it.
func (s *shell) delivered(err error) {
	m := s.sending
	s.sending = nil
	switch {
	case err == nil:
	case m.stopped: // not a failure: the stop gives it back with the rest
		s.held = append([]string{m.text}, s.held...)
	default:
		s.hint = failure(err)
		s.box.Restore(append([]string{m.text}, s.waiting...))
		s.waiting = nil
	}
}

// failure says why a message could not be sent, by its kind.
func failure(err error) string {
	var p *chat.Problem
	if errors.As(err, &p) {
		return render.TroubleWords(p.Trouble) + ": " + err.Error()
	}
	return err.Error()
}

// unsaved tells that no more of the conversation will come.
func (s *shell) unsaved() {
	s.chat.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	s.chat.Apply(chat.Event{Type: chat.Queue})
	s.chat.Apply(chat.Event{Type: chat.Notice, Level: "error", Text: unsavedNotice})
}

// measure reads the size of the terminal and reports whether it changed.
func (s *shell) measure() bool {
	cols, rows, err := s.Screen.Size()
	if err != nil || cols <= 0 || rows <= 0 {
		cols, rows = 80, 24
	}
	changed := cols != s.cols || rows != s.rows
	s.cols, s.rows = cols, rows
	return changed
}

// view is the conversation with what waits here added to its queue.
func (s *shell) view() render.View {
	c := s.chat
	var here []string
	if m := s.sending; m != nil && !m.stopped && !s.arrived(m) {
		here = append(here, m.text)
	}
	here = append(append(here, s.held...), s.waiting...)
	if len(here) > 0 {
		c.Queue.FollowUp = append(slices.Clone(c.Queue.FollowUp), here...)
	}
	hint := s.hint
	if s.leaving != nil {
		hint = leaveHint
	}
	return render.View{
		Chat: c, Text: s.box.Text(), Cursor: s.box.Cursor(),
		Width: s.cols, Height: s.rows, NoAsk: s.NoAsk, Hint: hint, Ask: s.askView(),
	}
}

// arrived reports whether the conversation already shows a message being sent.
func (s *shell) arrived(m *message) bool {
	if slices.Contains(s.chat.Queue.Steering, m.text) || slices.Contains(s.chat.Queue.FollowUp, m.text) {
		return true
	}
	return slices.ContainsFunc(s.chat.Items[min(m.items, len(s.chat.Items)):], func(it chat.Item) bool {
		return it.Kind == chat.KindUser && it.Text == m.text
	})
}

func (s *shell) paint() error {
	_, err := io.WriteString(s.Screen, s.painter.Paint(s.view()))
	return err
}

// leave leaves the conversation in the history of the terminal, without the box.
func (s *shell) leave() error {
	_, err := io.WriteString(s.Screen, s.painter.Close(s.chat, s.cols))
	return err
}
