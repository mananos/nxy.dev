package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// sizeEvery is how often the size of the terminal is looked at.
const sizeEvery = 100 * time.Millisecond

// frameEvery is the least time from a screen to the next one: what changes in
// between is drawn at once.
const frameEvery = time.Second / 30

// branchEvery is how often the branch is read again.
const branchEvery = 2 * time.Second

// Config is what the shell runs with.
type Config struct {
	Screen Screen
	Chat   Chat
	Words  *words.Words // of the language the person reads
	// Project names where the shell works, and Branch reads the branch it is on,
	// empty without git; with no Project there is no header.
	Project string
	Branch  func() string
	NoAsk   bool // tools run without asking
	NoColor bool // the terminal is given no color
	// Color256: it is given those of the table of 256, not of 24 bits.
	Color256 bool
	Choose   bool // the list of models opens at the start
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
	// Supply is what has to be installed before provider can be used, asked for
	// those that say so; nil if nothing can be installed.
	Supply func(provider string) (Supply, bool)
	// KeepDefaults saves the model and the effort, empty if not known, that new
	// chats start with; nil if there is no way to.
	KeepDefaults func(model, effort string) error
	// Warning is shown in the chat on opening, and not saved; empty says nothing.
	Warning string
	// Trial is the version in use if it is not a final one, which the screen
	// always says.
	Trial string
	// Updates is asked once, after the first screen, what there is new; nil if
	// there is no way to update.
	Updates Updates
	// Install is the line that installs the shell, shown by /update when there
	// is no Updates.
	Install string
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
	heading string // the title of the conversation
	box     input.Box
	keys    input.Decoder
	painter render.Painter
	names   map[string]string      // what the models are called
	named   chan map[string]string // what a read of them gave
	asked   string                 // the last model its name was looked for
	hint    string                 // of the last failure
	echo    echo                   // of hint, while the conversation may come to say it too

	cols, rows int

	branch          string      // the last one read
	branches        chan string // what a read of it gave
	reading, reread bool        // a read is under way, and one more is wanted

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

	recent  []recent      // the saved conversations offered at the start
	recents chan []recent // what the list of them gave

	newer string      // a new version to tell of, until a message is sent
	news  chan string // what Updates gave

	downloading string     // the version being downloaded, if one is
	found       chan found // what looking for a new version gave
	downloaded  chan taken // how a download ended

	installing string // the provider whose missing part is being installed, if one is
	supplies   chan supplied
	supplying  sync.WaitGroup // the install under way
	stale      atomic.Bool    // something was installed that the engine has not loaded

	menu      *picker       // the list that takes the keys, if any
	pane      render.Pane   // the view in place of the conversation, if any
	changes   chan change   // what came of the requests about the model
	requested chan struct{} // closed once the last of those requests ends
	changing  int           // changes of model or level not made yet
	offers    chan offered  // the commands of the engine
	copies    chan copied   // what came of copying

	ctx       context.Context
	records   <-chan session.Record // of the conversation; nil if none will come
	unfollow  context.CancelFunc    // of records
	last      int                   // number of the last record taken
	switching bool                  // another conversation is being opened
	before    string                // to be written before what is left at the end
	painted   time.Time             // when the last screen was drawn
	panics    chan any              // of what runs apart
	quitting  bool                  // /exit was asked for

	rejected string // the message refused for lack of a login, until one is made
	unusable bool   // the model of the conversation cannot be used
	fatal    error  // the terminal was not taken back: the shell ends

	noProvider bool // there is no provider ready, until a login
	pick       bool // the list of sessions opens after that login
}

// Run shows the conversation on the full screen and takes what is typed until
// the person leaves, the terminal is gone or ctx is cancelled. However it ends,
// also with a panic, the terminal is back as it was, with the conversation on
// it. It closes neither the screen nor the conversation, and it returns even if the engine does not answer: closing the
// conversation is what releases what was left waiting for it.
func Run(ctx context.Context, c Config) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if c.Guard == 0 {
		c.Guard = askGuard
	}
	s := &shell{Config: c, sent: make(chan error, 1), stops: make(chan chat.Pending, 1), named: make(chan map[string]string),
		branches: make(chan string, 1), recents: make(chan []recent, 1), refused: make(chan error), changes: make(chan change), offers: make(chan offered, 1), found: make(chan found), downloaded: make(chan taken), copies: make(chan copied), panics: make(chan any), gone: ctx.Done(), ctx: ctx}
	s.supplies = make(chan supplied)
	// after the terminal is back
	defer func() {
		cancel()
		s.waitInstall()
	}()
	s.painter.Words, s.painter.NoColor, s.painter.Color256 = c.Words, c.NoColor, c.Color256
	snapshot, last := c.Chat.Snapshot()
	s.chat, s.last, s.heading = snapshot, last, c.Chat.Title()
	s.follow(last)
	tick := time.NewTicker(sizeEvery)
	defer tick.Stop()
	var escape <-chan time.Time // the end of the wait for the rest of a key
	var due <-chan time.Time    // when what changed is drawn
	var again <-chan time.Time  // when the branch is read again
	if c.Branch != nil {
		s.branch = c.Branch() // for the first screen
		every := time.NewTicker(branchEvery)
		defer every.Stop()
		again = every.C
	}

	if err := c.Screen.Full(true); err != nil {
		return errors.Join(err, c.Screen.Full(false))
	}
	defer func() { err = errors.Join(err, s.leave()) }() // a panic goes on after it
	s.measure()
	if c.Warning != "" {
		s.chat.Apply(chat.Event{Type: chat.Notice, Level: "warning", Text: c.Warning})
	}
	s.painter.Note(s.chat)
	s.nextQuestion()
	s.unusable = c.Choose
	s.readRecent()
	s.readName()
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
	s.readNews() // only now, so that opening does not wait for it
	for {
		select {
		case <-ctx.Done():
			return nil
		case b, ok := <-c.Screen.Input():
			if !ok || s.press(s.keys.Feed(b)) {
				return nil
			}
			escape = nil
			if s.keys.Pending() {
				escape = time.After(input.EscWait)
			}
		case <-escape:
			escape = nil
			if s.press(s.keys.Flush()) {
				return nil
			}
		case r, ok := <-s.records:
			if !ok {
				s.records = nil
				s.unsaved()
				s.painter.Note(s.chat)
				break
			}
			s.last = r.N
			// renamed, or the first message of one that had no title
			if r.Title != nil || (s.heading == "" && r.Event != nil && r.Event.Type == chat.User) {
				s.heading = s.Chat.Title()
			}
			if r.Event != nil {
				s.chat.ApplyAt(*r.Event, r.At)
				s.painter.Note(s.chat)
				if r.Event.Type == chat.ToolEnded { // it may have changed branch
					s.readBranch()
				}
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
		case c := <-s.copies:
			s.told(c)
		case s.recent = <-s.recents:
		case s.names = <-s.named:
		case s.newer = <-s.news:
		case f := <-s.found:
			s.offer(f)
		case t := <-s.supplies:
			s.installEnded(t)
		case t := <-s.downloaded:
			s.installed(t)
		case c := <-s.changes:
			s.changed(c)
		case err := <-s.refused:
			s.hint = s.failure(err)
		case queued := <-s.stops:
			s.stopped = &queued
		case <-s.leaving:
			s.leaving = nil
		case p := <-s.panics:
			panic(p)
		case <-again:
			s.readBranch()
			continue
		case b := <-s.branches:
			s.reading = false
			if s.reread {
				s.reread = false
				s.readBranch()
			}
			if b == s.branch {
				continue
			}
			s.branch = b
		case <-tick.C:
			if !s.measure() && !s.timing() {
				continue
			}
		case <-due:
			due = nil
		}
		if s.fatal != nil {
			return nil // leaving says it
		}
		s.settle()
		s.nextQuestion()
		s.dispatch()
		s.readName()
		s.hush() // before what it goes by changes again
		if due != nil {
			continue
		}
		if left := frameEvery - time.Since(s.painted); left > 0 {
			due = time.After(left)
			continue
		}
		if err := s.paint(); err != nil {
			return err
		}
	}
}

// aside runs f apart. A panic there goes on in the loop, so that the terminal is
// left as it was.
func (s *shell) aside(f func()) {
	go func() {
		defer func() {
			if p := recover(); p != nil {
				select {
				case s.panics <- fmt.Sprintf("%v\n\n%s", p, debug.Stack()):
				case <-s.gone:
				}
			}
		}()
		f()
	}()
}

// readBranch reads the branch apart, one read at a time.
func (s *shell) readBranch() {
	switch {
	case s.Branch == nil:
	case s.reading:
		s.reread = true
	default:
		s.reading = true
		read := s.Branch
		s.aside(func() { s.branches <- read() })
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
		s.aside(func() {
			names, err := engine.Commands()
			s.offers <- offered{names, err}
		})
		return
	}
	s.aside(func() { s.sent <- engine.Send(m.text) })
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

// timing reports whether something is running, whose time is to be drawn again.
func (s *shell) timing() bool {
	return s.chat.Turn.Running && (!s.chat.Turn.Began.IsZero() ||
		slices.ContainsFunc(s.chat.Items[s.chat.Turn.Start:], func(it chat.Item) bool {
			return it.Kind == chat.KindTool && it.Open
		}))
}

// readNews asks apart whether there is a new version.
func (s *shell) readNews() {
	u, ctx := s.Updates, s.ctx
	if u == nil {
		return
	}
	s.news = make(chan string, 1)
	s.aside(func() { s.news <- u.Newer(ctx) })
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
	if hint == "" && s.newer != "" {
		hint = s.Words.Say("shell.news", "version", s.newer)
	}
	if s.leaving != nil {
		hint = s.Words.Say("shell.leave_hint")
	}
	v := render.View{
		ModelName: s.names[s.chat.Model],
		Words:     s.Words, Chat: c, Text: s.box.Text(), Cursor: s.box.Cursor(),
		Width: s.cols, Height: s.rows, NoAsk: s.NoAsk, Trial: s.Trial, Hint: hint, Ask: s.askView(), Menu: s.menuView(), Pane: s.paneView(),
		Now: time.Now(), Title: s.heading, Project: s.Project, Branch: s.branch,
	}
	for _, r := range s.recent {
		v.Recent = append(v.Recent, r.Recent)
	}
	v.Marked = s.marked(v)
	return v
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
	s.painted = time.Now()
	frame := s.painter.Paint(s.view())
	if frame == "" {
		return nil
	}
	_, err := io.WriteString(s.Screen, frame)
	return err
}

// leave gives the terminal back as it was and writes the conversation on it,
// without the box. The screen goes first: the terminal is back even if what
// follows fails.
func (s *shell) leave() error {
	off := s.Screen.Full(false)
	if s.fatal != nil { // the terminal was not taken back: it is not held
		off = nil
	}
	_, err := io.WriteString(s.Screen, s.before+s.painter.Close(s.chat, s.cols))
	return errors.Join(s.fatal, off, err)
}
