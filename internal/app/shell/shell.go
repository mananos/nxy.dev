package shell

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// sizeEvery is how often the size of the terminal is looked at.
const sizeEvery = 100 * time.Millisecond

// Config is what the shell runs with.
type Config struct {
	Screen  Screen
	Chat    Chat
	Words   *words.Words // of the language the person reads
	NoAsk   bool         // tools run without asking
	NoColor bool         // NO_COLOR was asked for
	Choose  bool         // the list of models opens at the start
	// Asked is the model that was asked for and cannot be used, if Choose;
	// empty leaves the one of the conversation.
	Asked string
	// NoProvider: there is no provider ready, so the list to sign in to one
	// opens at the start, before the other lists.
	NoProvider bool
	Resumed    bool // the conversation is a saved one: only its last part is shown
	Pick       bool // the list of sessions opens at the start
	// Sessions are the saved ones; nil if there is no way to change. ID is the
	// one going on.
	Sessions Sessions
	ID       string
	// Guard is how long a new question does not take keys; 0 for the usual
	// time, less for none.
	Guard time.Duration
	// Login runs the program that signs in to a provider, with the terminal it
	// is lent; nil if there is no way to sign in.
	Login func(provider string, way chat.LoginWay) (Entered, error)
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
	echo    echo   // of hint, while the conversation may come to say it too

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

	menu      *picker       // the list that takes the keys, if any
	changes   chan change   // what came of the requests about the model
	requested chan struct{} // closed once the last of those requests ends
	changing  int           // changes of model or level not made yet
	offers    chan offered  // the commands of the engine

	ctx       context.Context
	records   <-chan session.Record // of the conversation; nil if none will come
	unfollow  context.CancelFunc    // of records
	last      int                   // number of the last record taken
	switching bool                  // another conversation is being opened
	before    string                // to be written before the next frame
	quitting  bool                  // /exit was asked for

	rejected string // the message refused for lack of a login, until one is made
	unusable bool   // the model of the conversation cannot be used
	fatal    error  // the terminal was not taken back: the shell ends

	noProvider bool // there is no provider ready, until a login
	pick       bool // the list of sessions opens after that login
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
		refused: make(chan error), changes: make(chan change), offers: make(chan offered, 1), gone: ctx.Done(), ctx: ctx}
	s.painter.Words, s.painter.NoColor = c.Words, c.NoColor
	snapshot, last := c.Chat.Snapshot()
	s.chat, s.last = snapshot, last
	s.follow(last)
	tick := time.NewTicker(sizeEvery)
	defer tick.Stop()
	var escape <-chan time.Time // the end of the wait for the rest of a key

	s.measure()
	s.nextQuestion()
	s.unusable = c.Choose
	switch {
	case c.NoProvider:
		if c.Resumed {
			s.resumed(false, "")
		}
		s.offerLogin(c.Pick, c.Asked)
	case c.Resumed:
		s.resumed(c.Choose, c.Asked)
	case c.Pick:
		s.sessions("")
	case c.Choose:
		s.models("")
	}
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
		case r, ok := <-s.records:
			if !ok {
				s.records = nil
				s.unsaved()
				break
			}
			s.last = r.N
			if r.Event != nil {
				s.chat.Apply(*r.Event)
				if r.Event.Type == chat.Model {
					s.unusable = false
					if p := s.menu; p != nil && p.start != nil && !p.moved && !p.loading {
						p.stand()
					}
				}
				if r.Event.Type == chat.Question {
					s.reasked(r.Event.ID)
				}
			}
		case err := <-s.sent:
			s.delivered(err)
		case o := <-s.offers:
			s.checked(o)
		case c := <-s.changes:
			s.changed(c)
		case err := <-s.refused:
			s.hint = s.failure(err)
		case queued := <-s.stops:
			s.stopped = &queued
		case <-s.leaving:
			s.leaving = nil
		case <-tick.C:
			if !s.measure() {
				continue
			}
		}
		if s.fatal != nil {
			return s.leave()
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
	if s.stopping || s.sending != nil || s.changing > 0 || len(s.waiting) == 0 {
		return
	}
	m := &message{text: s.waiting[0], items: len(s.chat.Items)}
	s.waiting, s.sending = s.waiting[1:], m
	engine := s.Chat
	if _, ok := unsure(m.text); ok {
		go func() {
			names, err := engine.Commands()
			s.offers <- offered{names, err}
		}()
		return
	}
	go func() { s.sent <- engine.Send(m.text) }()
}

// delivered takes what Send returned. A message that did not get there goes back
// to the box, with the ones behind it.
func (s *shell) delivered(err error) {
	m := s.sending
	s.sending = nil
	switch {
	case err == nil:
		s.rejected = ""
	case m.stopped: // not a failure: the stop gives it back with the rest
		s.held = append([]string{m.text}, s.held...)
	default:
		var p *chat.Problem
		if errors.As(err, &p) && p.Trouble == chat.TroubleLogin { // as it goes back to the box
			s.rejected = strings.Join(append([]string{m.text}, s.waiting...), "\n")
		}
		s.failed(err, s.restore(m.text))
	}
}

// failure says why something could not be done, by its kind.
func (s *shell) failure(err error) string {
	var p *chat.Problem
	if errors.As(err, &p) {
		return render.Explain(s.Words, p.Trouble, s.Words.Error(err))
	}
	return s.Words.Error(err)
}

// echo is a hint that says what a notice or the end of a turn may say too.
type echo struct {
	hint  string // the one it is of: another one has no echo
	said  string // what the conversation says of it
	named bool   // a notice that has said in it is enough
	left  string // of the hint, once the conversation says it
}

// failed shows why something was not done. restored: a message went back to the
// box.
func (s *shell) failed(err error, restored bool) {
	s.hint = s.failure(err)
	s.echo = echo{hint: s.hint, said: s.Words.Error(err)}
	if restored { // all that is left to say once the conversation tells it
		s.echo.left = s.Words.Say("shell.back_to_box")
	}
}

// hush takes out of the hint what the conversation already says since the last
// message it took.
func (s *shell) hush() {
	e := s.echo
	if e.said == "" || s.hint != e.hint {
		return
	}
	told := s.chat.Turn.Result == chat.Failed && s.chat.Turn.Error == e.said
	for i := len(s.chat.Items) - 1; i >= 0 && !told && s.chat.Items[i].Kind != chat.KindUser; i-- {
		it := s.chat.Items[i]
		told = it.Kind == chat.KindNotice && it.Level == "error" &&
			(it.Text == e.said || e.named && strings.Contains(it.Text, e.said))
	}
	if told {
		s.hint, s.echo = e.left, echo{}
	}
}

// unsaved tells that no more of the conversation will come.
func (s *shell) unsaved() {
	s.chat.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	s.chat.Apply(chat.Event{Type: chat.Queue})
	s.chat.Apply(chat.Event{Type: chat.Notice, Level: "error", Text: s.Words.Say("shell.unsaved")})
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
		hint = s.Words.Say("shell.leave_hint")
	}
	return render.View{
		Words: s.Words, Chat: c, Text: s.box.Text(), Cursor: s.box.Cursor(),
		Width: s.cols, Height: s.rows, NoAsk: s.NoAsk, Hint: hint, Ask: s.askView(), Menu: s.menuView(),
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
	s.hush()
	frame := s.before + s.painter.Paint(s.view())
	s.before = ""
	_, err := io.WriteString(s.Screen, frame)
	return err
}

// leave leaves the conversation in the history of the terminal, without the box.
func (s *shell) leave() error {
	_, err := io.WriteString(s.Screen, s.before+s.painter.Close(s.chat, s.cols))
	return errors.Join(s.fatal, err)
}
