package shell

import (
	"cmp"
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

// sizeEvery is how often the size of the terminal is looked at while something
// runs, whose time is drawn again too; restEvery, while nothing does: short
// enough for a resize not to be seen broken.
const (
	sizeEvery = 100 * time.Millisecond
	restEvery = 150 * time.Millisecond
	// settledAfter is how long after the last change of size the screen is drawn
	// whole once more: the console may have erased some of it in the middle.
	settledAfter = 500 * time.Millisecond
)

// frameEvery is the least time from a screen to the next one, but for that of a
// key, which is drawn at once: what else changes in between is drawn together.
const frameEvery = 16 * time.Millisecond

// lightEvery is how often the light that says there is work is drawn again.
const lightEvery = 80 * time.Millisecond

// branchEvery is how often the branch is read again.
const branchEvery = 5 * time.Second

// filesEvery is how long the files of the project are offered before they are
// read again.
const filesEvery = 10 * time.Second

// Config is what the shell runs with.
type Config struct {
	Screen Screen
	Chat   Chat
	Words  *words.Words // of the language the person reads
	// Project names where the shell works, and Branch reads the branch it is on,
	// empty without git; with no Project there is no header.
	Project string
	Branch  func() string
	// Files reads the files of the project that an @ offers, by their path from
	// the folder; nil if none are.
	Files   func(context.Context) []string
	NoAsk   bool // tools run without asking
	NoColor bool // the terminal is given no color
	// NoAnimation: nothing moves on the screen; nor does it with NoColor.
	NoAnimation bool
	// NoSound: the end of a turn and a question do not sound.
	NoSound bool
	// Away is how long without a key it takes for them to sound; 0 for the usual
	// time, less for none.
	Away time.Duration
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
	// Memory is that of the project; nil if there is none.
	Memory Memory
	// Guard is how long a new question does not take keys; 0 for the usual
	// time, less for none.
	Guard time.Duration
	// InfoFor and ErrorFor are how long a hint stays, of what only tells and of
	// what went wrong; 0 for the usual times.
	InfoFor, ErrorFor time.Duration
	// Login runs the program that signs in to a provider, with the terminal it
	// is lent; nil if there is no way to sign in.
	Login func(provider string, way chat.LoginWay) (Entered, error)
	// Supply is what has to be installed before provider can be used, asked for
	// those that say so; nil if nothing can be installed.
	Supply func(provider string) (Supply, bool)
	// KeepDefaults saves the model and the effort, empty if not known, that new
	// chats start with; nil if there is no way to.
	KeepDefaults func(model, effort string) error
	// HasDefaults says whether a model is saved for the new chats, asked on
	// choosing one: without it, choosing also saves. Nil is as if there were.
	HasDefaults func() bool
	// Warning is shown in the chat on opening, and not saved; empty says nothing.
	Warning string
	// Trial is the version in use if it is not a final one, which the screen
	// always says.
	Trial string
	// Updates is asked once, after the first screen, what there is new; nil if
	// there is no way to update.
	Updates Updates
	// Later looks apart, after the first screen and Updates.Newer, for a notice
	// that is shown in the chat and not saved; empty says nothing, and nil is
	// nothing to look for. Leaving does not wait for it.
	Later func(context.Context) string
	// Install is the line that installs the shell, shown by /update when there
	// is no Updates.
	Install string
}

// message is one that waits to be given to the engine, or was, and Send has not
// returned yet.
type message struct {
	text    string
	later   bool // it waits for the running turn to end
	items   int  // of the conversation when it was given
	stopped bool // a stop was asked for afterwards
	at      time.Time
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
	pace    pace                   // of the text of the model
	names   map[string]string      // what the models are called
	named   chan map[string]string // what a read of them gave
	asked   string                 // the last model its name was looked for
	hint    string                 // over the box, set by say, warn and underWay
	fades   <-chan time.Time       // when it goes, if it does
	echo    echo                   // of hint, while the conversation may come to say it too

	cols, rows int

	branch          string      // the last one read
	branches        chan string // what a read of it gave
	reading, reread bool        // a read is under way, and one more is wanted

	ask       *asking              // the question that takes the keys, if any
	answered  map[string]bool      // questions answered here
	questions chat.OpenQuestions   // of the conversation
	kept      map[string]input.Box // what was written for one left unanswered
	refused   chan error           // an Answer that failed
	gone      <-chan struct{}      // closed once Run returns

	// the messages go one at a time, so that they arrive in order
	waiting []message
	sending *message
	sent    chan error // what Send returned
	// summing is the compaction under way, if any, and summed what it returned
	summing *summary
	summed  chan error
	// summingSince is when what sums up, asked here or not, was first seen
	summingSince time.Time
	// coming is the message seen before the engine has it in the conversation,
	// and givenUp when it is no longer waited for, once taken
	coming  *message
	givenUp <-chan time.Time

	stopping bool
	held     []message         // what waited here when the stop was asked for
	stops    chan chat.Pending // what Stop returned
	stopped  *chat.Pending     // the same, once taken

	leaving <-chan time.Time // not nil after a first Ctrl+C, while it counts

	recent  []recent      // the saved conversations offered at the start
	recents chan []recent // what the list of them gave
	chosen  int           // the number of the one the arrows are on, 0 for none

	newer string      // a new version to tell of, until a message is sent
	news  chan string // what Updates gave
	later chan string // what Later gave

	older chan []string // the messages sent before, once read

	downloading string     // the version being downloaded, if one is
	found       chan found // what looking for a new version gave
	downloaded  chan taken // how a download ended

	installing string // the provider whose missing part is being installed, if one is
	supplies   chan supplied
	supplying  sync.WaitGroup // the install under way
	// providerNames are what the providers are called, by id: written and read
	// apart
	providerNames sync.Map
	providersRead bool        // they were asked for, at rest
	stale         atomic.Bool // something was installed that the engine has not loaded

	find *input.Box // what is searched, nil while nothing is
	// remembering is the view of the memory, if open, and memories what was read
	remembering *remembering
	memories    chan recalled
	menu        *picker       // the list that takes the keys, if any
	pane        render.Pane   // the view in place of the conversation, if any
	changes     chan change   // what came of the requests about the model
	requested   chan struct{} // closed once the last of those requests ends
	changing    int           // changes of model or level not made yet
	offers      chan offered  // the commands of the engine
	list        completion    // of commands, over the box
	files       projectFiles  // that an @ offers
	copies      chan copied   // what came of copying
	pasting     *pasting      // the read of the clipboard under way, if any
	pastes      chan clipboard

	ctx       context.Context
	records   <-chan session.Record // of the conversation; nil if none will come
	unfollow  context.CancelFunc    // of records
	last      int                   // number of the last record taken
	switching bool                  // another conversation is being opened
	before    string                // to be written before what is left at the end
	painted   time.Time             // when the last screen was drawn
	panics    chan any              // of what runs apart
	quitting  bool                  // /exit was asked for

	// retried: the failure was tried again, or a message went back to the box
	// since, until a turn starts or ends
	retried  bool
	alerts   alerts // the title of the window and the sounds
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
	c.InfoFor, c.ErrorFor = cmp.Or(c.InfoFor, infoFor), cmp.Or(c.ErrorFor, errorFor)
	c.Away = max(0, cmp.Or(c.Away, awayAfter))
	s := &shell{Config: c, sent: make(chan error, 1), summed: make(chan error, 1), stops: make(chan chat.Pending, 1), named: make(chan map[string]string),
		branches: make(chan string, 1), recents: make(chan []recent, 1), refused: make(chan error), changes: make(chan change), offers: make(chan offered, 1), found: make(chan found), downloaded: make(chan taken), copies: make(chan copied), pastes: make(chan clipboard), panics: make(chan any), gone: ctx.Done(), ctx: ctx}
	s.alerts.touched = time.Now()
	s.supplies = make(chan supplied)
	s.memories = make(chan recalled)
	s.list.read = make(chan engineCommands, 1)
	s.files.read = make(chan []string, 1)
	// after the terminal is back
	defer func() {
		cancel()
		s.waitInstall()
	}()
	s.painter.Words, s.painter.NoColor, s.painter.Color256 = c.Words, c.NoColor, c.Color256
	snapshot, last := c.Chat.Snapshot()
	s.chat, s.last, s.heading = snapshot, last, c.Chat.Title()
	s.follow(last)
	every := restEvery // of tick
	tick := time.NewTicker(every)
	defer tick.Stop()
	var escape <-chan time.Time  // the end of the wait for the rest of a key
	var due <-chan time.Time     // when what changed is drawn
	var again <-chan time.Time   // when the branch is read again
	var settled <-chan time.Time // when a new size is drawn once more
	if c.Branch != nil {
		s.branch = c.Branch() // for the first screen
		branches := time.NewTicker(branchEvery)
		defer branches.Stop()
		again = branches.C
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
	s.readSent()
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
	s.notify()
	if err := s.paint(); err != nil {
		return err
	}
	s.readNews()           // only now, so that opening does not wait for it
	var light *time.Ticker // only while something moves
	defer func() {
		if light != nil {
			light.Stop()
		}
	}()
	for {
		var beat <-chan time.Time
		switch moving := s.animates(); {
		case moving && light == nil:
			light = time.NewTicker(lightEvery)
		case !moving && light != nil:
			light.Stop()
			light = nil
		}
		if light != nil {
			beat = light.C
		}
		wanted := restEvery
		if s.timing() {
			wanted = sizeEvery
		}
		if wanted != every {
			every = wanted
			tick.Reset(every)
		}
		keyed := false // a key was taken
		select {
		case <-ctx.Done():
			return nil
		case b, ok := <-c.Screen.Input():
			if !ok {
				return nil
			}
			keys := s.keys.Feed(b)
			if s.press(keys) {
				return nil
			}
			keyed = len(keys) > 0
			escape = nil
			if s.keys.Pending() {
				escape = time.After(input.EscWait)
			}
		case <-escape:
			escape = nil
			if s.press(s.keys.Flush()) {
				return nil
			}
			keyed = true
		case r, ok := <-s.records:
			if !ok {
				s.records = nil
				s.unsaved()
				s.painter.Note(s.chat)
				break
			}
			s.last = r.N
			// a turn that ends without the message on its way leaves nothing to wait for
			if r.Event != nil && r.Event.Type == chat.TurnEnded && s.coming != s.sending {
				s.expectNo()
			}
			// renamed, or the first message of one that had no title
			if r.Title != nil || (s.heading == "" && r.Event != nil && r.Event.Type == chat.User) {
				s.heading = s.Chat.Title()
			}
			if r.Event != nil {
				if r.Event.Type == chat.TurnStarted || r.Event.Type == chat.TurnEnded {
					s.retried = false
				}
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
		case err := <-s.summed:
			s.summedUp(err)
		case o := <-s.offers:
			s.checked(o)
		case c := <-s.list.read:
			s.commandsRead(c)
		case all := <-s.files.read:
			s.filesRead(all)
		case c := <-s.copies:
			s.told(c)
		case c := <-s.pastes:
			if s.pasteRead(c) {
				return nil
			}
			keyed = true
		case s.recent = <-s.recents:
		case s.names = <-s.named:
		case s.newer = <-s.news:
		case text := <-s.later:
			if text != "" {
				s.chat.Apply(chat.Event{Type: chat.Notice, Level: "warning", Text: text})
			}
		case sent := <-s.older:
			s.box.Remember(sent)
		case f := <-s.found:
			s.offer(f)
		case m := <-s.memories:
			s.took(m)
		case t := <-s.supplies:
			s.installEnded(t)
		case t := <-s.downloaded:
			s.installed(t)
		case c := <-s.changes:
			s.changed(c)
		case err := <-s.refused:
			s.warn(s.failure(err))
		case <-s.fades:
			s.unhint()
		case <-s.givenUp:
			s.expectNo()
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
			if s.measure() {
				settled = time.After(settledAfter)
			} else if !s.timing() {
				continue
			}
		case <-settled:
			settled = nil
			s.painter.Invalidate()
		case <-beat:
		case <-due:
			due = nil
		}
		if s.fatal != nil {
			return nil // leaving says it
		}
		s.settle()
		s.nextQuestion()
		if s.ask != nil { // a question that arrives closes the memory
			s.closeMemory()
		}
		s.dispatch()
		s.land()
		s.readName()
		if keyed {
			s.alerts.touched = time.Now()
		}
		s.notify()
		s.hush() // before what it goes by changes again
		if !keyed {
			if due != nil {
				continue
			}
			if left := frameEvery - time.Since(s.painted); left > 0 {
				due = time.After(left)
				continue
			}
		}
		if err := s.paint(); err != nil {
			return err
		}
		due = nil
		if s.pace.behind { // the rest of the text goes on the next frames
			due = time.After(frameEvery)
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
	if s.stopping || s.summing != nil || s.sending != nil || s.changing > 0 || len(s.waiting) == 0 {
		return
	}
	m := &s.waiting[0]
	m.items, m.at = len(s.chat.Items), time.Now()
	s.waiting, s.sending = s.waiting[1:], m
	s.expect(m)
	engine := s.Chat
	if _, ok := unsure(m.text); ok {
		s.aside(func() {
			commands, err := engine.Commands()
			s.offers <- offered{commands, err}
		})
		return
	}
	s.aside(func() { s.sent <- give(engine, m) })
}

// delivered takes what Send returned. A message that did not get there goes back
// to the box, with the ones behind it.
func (s *shell) delivered(err error) {
	m := s.sending
	s.sending = nil
	if err != nil && s.coming == m {
		s.expectNo()
	}
	switch {
	case err == nil:
		s.rejected = ""
		s.taken(m)
	case m.stopped: // not a failure: the stop gives it back with the rest
		s.held = append([]message{*m}, s.held...)
	default:
		s.retried = true // it goes with Enter, from the box
		var p *chat.Problem
		if errors.As(err, &p) && p.Trouble == chat.TroubleLogin { // as it goes back to the box
			s.rejected = strings.Join(append([]string{m.text}, texts(s.waiting)...), "\n")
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
	s.warn(s.failure(err))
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
		s.hint, s.echo = e.left, echo{} // it goes when the whole of it would have
	}
}

// unsaved tells that no more of the conversation will come.
func (s *shell) unsaved() {
	s.expectNo()
	s.chat.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	s.chat.Apply(chat.Event{Type: chat.Queue})
	s.chat.Apply(chat.Event{Type: chat.Notice, Level: "error", Text: s.Words.Say("shell.unsaved")})
}

// timing reports whether something is running, whose time is to be drawn again.
func (s *shell) timing() bool {
	return s.coming != nil || s.summing != nil || s.chat.Compacting || s.chat.Turn.Running && (!s.chat.Turn.Began.IsZero() ||
		slices.ContainsFunc(s.chat.Items[s.chat.Turn.Start:], func(it chat.Item) bool {
			return it.Kind == chat.KindTool && it.Open
		}))
}

// animates reports whether something moves on the screen: there is a turn that
// does not wait for the person, and the terminal is given colors.
func (s *shell) animates() bool {
	return !s.NoAnimation && !s.NoColor && s.ask == nil && (s.coming != nil || s.chat.Turn.Running || s.chat.Compacting || s.summing != nil)
}

// readNews asks apart whether there is a new version, and then looks for what
// comes later: in that order, as both may ask for the releases.
func (s *shell) readNews() {
	u, later, ctx := s.Updates, s.Later, s.ctx
	if u == nil && later == nil {
		return
	}
	news, late := make(chan string, 1), make(chan string, 1)
	s.news, s.later = news, late
	s.aside(func() {
		if u != nil {
			news <- u.Newer(ctx)
		}
		if later != nil {
			late <- later(ctx)
		}
	})
}

// readSent reads apart the messages sent before, so that opening does not wait
// for them.
func (s *shell) readSent() {
	store := s.Sessions
	if store == nil {
		return
	}
	s.older = make(chan []string, 1)
	s.aside(func() {
		sent, _ := store.Sent(input.Kept) // without them there is only what is sent now
		s.older <- sent
	})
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
	now := time.Now()
	c := s.paced(s.chat, now)
	c.Compacting = c.Compacting || s.summing != nil // also before the engine says so
	switch {
	case !c.Compacting:
		s.summingSince = time.Time{}
	case s.summingSince.IsZero():
		s.summingSince = now
	}
	var here []message
	if m := s.sending; m != nil && m != s.coming && !m.stopped && !s.arrived(m) {
		here = append(here, *m)
	}
	here = append(append(here, s.held...), s.waiting...)
	c.Queue.Steering, c.Queue.FollowUp = slices.Clip(c.Queue.Steering), slices.Clip(c.Queue.FollowUp)
	for _, m := range here {
		if m.later {
			c.Queue.FollowUp = append(c.Queue.FollowUp, m.text)
		} else {
			c.Queue.Steering = append(c.Queue.Steering, m.text)
		}
	}
	hint := s.hint
	if hint == "" {
		hint = s.ongoing()
	}
	if hint == "" && s.newer != "" {
		hint = s.Words.Say("shell.news", "version", s.newer)
	}
	if s.leaving != nil {
		hint = s.Words.Say("shell.leave_hint")
	}
	s.fit()
	typed, cursor := s.box.Shown()
	v := render.View{
		ModelName: s.names[s.chat.Model],
		Find:      s.findView(),
		Words:     s.Words, Chat: c, Text: typed, Cursor: cursor,
		Width: s.cols, Height: s.rows, NoAsk: s.NoAsk, Trial: s.Trial, Hint: hint, Ask: s.askView(), Menu: s.menuView(), List: s.listView(), Pane: s.paneView(),
		Now: now, Title: s.heading, Project: s.Project, Branch: s.branch, Animate: s.animates(),
		NoRetry: s.noRetry(), SummingSince: s.summingSince,
	}
	if m := s.coming; m != nil && !s.arrived(m) {
		v.Sent, v.SentAt = m.text, m.at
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
