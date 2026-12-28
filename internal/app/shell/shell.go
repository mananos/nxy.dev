package shell

import (
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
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
	Files   Files // of the project, that an @ offers; nil if none are
	Modes   Modes // how much is asked
	NoColor bool  // the terminal is given no color
	// NoAnimation: nothing moves on the screen; nor does it with NoColor.
	NoAnimation bool
	// Alerts is what tells a person who looks elsewhere.
	Alerts Alerts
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
	// Settings are those of /config; nil if they cannot be seen.
	Settings Settings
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

// Alerts is how the shell tells a person who looks elsewhere.
type Alerts struct {
	// Mute: nothing sounds.
	Mute bool
	// Away is how long without a key it takes to sound; 0 for the usual time,
	// less for none.
	Away time.Duration
	// Done, Failed and Waiting are the tones of a turn that ends, of one that
	// fails and of a question; empty for the usual ones.
	Done, Failed, Waiting string
	// AlmostFull is the percentage of the context from which the chat is said to
	// be almost full; 0 does not say it.
	AlmostFull int
}

// Modes is what the shell is given of the modes.
type Modes struct {
	// Start is the one the engine of the first conversation is launched with, and
	// Opened.Mode that of the ones switched to; empty is chat.ModeManual.
	Start chat.Mode
	// Keep saves the one new chats start with; nil if there is no way to.
	Keep func(chat.Mode) error
}

// shell is the state of Run: the conversation, the box, what it is drawn with
// and the parts, each the owner of its state, which shell coordinates. Only its
// loop touches it: what may take long runs apart, with aside, and comes back as
// functions that the loop runs.
type shell struct {
	Config
	chat    chat.Chat
	heading string // the title of the conversation
	box     input.Box
	keys    input.Decoder
	drawing

	names   modelNames // of the models and the providers
	notice  notices    // the hint over the box, set by say, warn and underWay
	branch  gitBranch
	asks    questions
	msgs    outbox
	summing compaction
	recents recents // the saved conversations offered at the start

	leaving context.CancelFunc // not nil after a first Ctrl+C, while it counts

	installs installs // what is installed and downloaded

	find     finding      // the search of the conversation
	views                 // those over it that take their keys
	menu     menu         // the list that takes the keys, if any
	pane     render.Pane  // the view in place of the conversation, if any
	list     completion   // of commands, over the box
	files    projectFiles // that an @ offers
	requests              // about the model
	clip     clipboard    // the read of it under way, if any
	pics     pictures     // the images added to the box

	ctx   context.Context           // ends when Run returns
	backs chan func(*shell) outcome // what comes back from what runs apart
	feed  following                 // the records of the conversation

	alerts  alerts    // the title of the window and the sounds
	signing signingIn // what waits for a login
	ending            // how it ends
}

// ending is how the shell ends, and what is left of it.
type ending struct {
	before   string // to be written before what is left at the end
	quitting bool   // the person leaves: /exit or a second Ctrl+C
	fatal    error  // the terminal was not taken back: the shell ends
}

// Run shows the conversation on the full screen and takes what is typed until
// the person leaves, the terminal is gone or ctx is cancelled. However it ends,
// also with a panic, the terminal is back as it was, with the conversation on
// it. It closes neither the screen nor the conversation, and it returns even if the engine does not answer: closing the
// conversation is what releases what was left waiting for it.
func Run(ctx context.Context, c Config) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := build(ctx, c)
	// after the terminal is back
	defer func() {
		cancel()
		s.waitInstall()
	}()
	s.watchBranch()
	if err := s.Screen.Full(true); err != nil {
		return errors.Join(err, s.Screen.Full(false))
	}
	defer func() { err = errors.Join(err, s.leave()) }() // a panic goes on after it
	if err := s.begin(); err != nil {
		return err
	}
	return s.loop()
}

// build puts the shell together, with the conversation it starts on. ctx ends
// when it does.
func build(ctx context.Context, c Config) *shell {
	if c.Guard == 0 {
		c.Guard = askGuard
	}
	c.InfoFor, c.ErrorFor = cmp.Or(c.InfoFor, infoFor), cmp.Or(c.ErrorFor, errorFor)
	c.Alerts.Away = max(0, cmp.Or(c.Alerts.Away, awayAfter))
	c.Alerts.Done = cmp.Or(c.Alerts.Done, "soft")
	c.Alerts.Failed = cmp.Or(c.Alerts.Failed, "low")
	c.Alerts.Waiting = cmp.Or(c.Alerts.Waiting, "double")
	s := &shell{Config: c, ctx: ctx, backs: make(chan func(*shell) outcome)}
	s.pics.most = mostImages
	s.alerts.touched = time.Now()
	s.painter.Words, s.painter.NoColor, s.painter.Color256 = c.Words, c.NoColor, c.Color256
	snapshot, last := c.Chat.Snapshot()
	s.chat, s.feed.last, s.heading = snapshot, last, c.Chat.Title()
	s.follow(last)
	return s
}

// begin draws the first screen, with what opens at the start, and then asks for
// what can come later.
func (s *shell) begin() error {
	s.measure()
	if s.Warning != "" {
		s.chat.Apply(chat.Event{Type: chat.Notice, Level: "warning", Text: s.Warning})
	}
	s.painter.Note(s.chat)
	s.nextQuestion()
	s.signing.unusable = s.Choose
	s.readRecent()
	s.readSent()
	s.readName()
	switch {
	case s.NoProvider:
		if s.Resumed {
			s.resumed(false, "")
		}
		s.offerLogin(s.Pick, s.Asked)
	case s.Resumed:
		s.resumed(s.Choose, s.Asked)
	case s.Pick:
		s.sessions("")
	case s.Choose:
		s.models("")
	}
	s.notify()
	if err := s.paint(); err != nil {
		return err
	}
	s.readNews() // only now, so that opening does not wait for it
	return nil
}

// record takes a record of the conversation; without ok, no more will come.
func (s *shell) record(r session.Record, ok bool) {
	if !ok {
		s.feed.records = nil
		s.unsaved()
		s.painter.Note(s.chat)
		return
	}
	s.feed.last = r.N
	if r.Event != nil {
		s.msgs.recorded(r.Event.Type)
	}
	// renamed, or the first message of one that had no title
	if r.Title != nil || (s.heading == "" && r.Event != nil && r.Event.Type == chat.User) {
		s.heading = s.Chat.Title()
	}
	if r.Event == nil {
		return
	}
	s.chat.ApplyAt(*r.Event, r.At)
	s.painter.Note(s.chat)
	if r.Event.Type == chat.ToolEnded { // it may have changed branch
		s.readBranch()
	}
	if r.Event.Type == chat.Model {
		s.names.chosen = ""
		s.signing.unusable = false
		s.menu.restand()
	}
	if r.Event.Type == chat.Question {
		s.asks.reasked(r.Event.ID)
	}
}

// dispatch gives the engine the next message, if none is on its way.
func (s *shell) dispatch() {
	if s.summing.running || s.changing > 0 {
		return
	}
	m := s.msgs.next(len(s.chat.Items), time.Now())
	if m == nil {
		return
	}
	// the model may have changed while it waited
	if len(m.draft.Images) > 0 && s.blind() {
		s.restore(s.msgs.drop())
		s.msgs.retried = true
		s.unhint()
		return
	}
	_, m.command = unsure(m.draft.Text)
	s.msgs.expect(m, s.chat.Turn.Running)
	engine := s.Chat
	if m.command {
		s.aside(func(_ context.Context, back comeBack) {
			commands, err := engine.Commands()
			back(drawn(func(s *shell) { s.checked(offered{commands, err}) }))
		})
		return
	}
	s.send(m)
}

// send gives the engine m, apart.
func (s *shell) send(m *message) {
	engine := s.Chat
	s.aside(func(_ context.Context, back comeBack) {
		err := give(engine, m)
		back(drawn(func(s *shell) { s.delivered(err) }))
	})
}

// delivered takes what Send returned. A message that did not get there goes back
// to the box, with the ones behind it.
func (s *shell) delivered(err error) {
	back, wait := s.msgs.delivered(err)
	if e := s.msgs.edit; e != nil && e.onWay { // the engine has it now
		e.onWay = false
		s.withdraw(e)
	}
	if wait {
		s.msgs.awaiting(s.after(quietAfter, drawn(func(s *shell) { s.msgs.expectNo() })))
	}
	if back != nil {
		s.box.Restore(back)
		s.failed(err, true)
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

// failed shows why something was not done. restored: a message went back to the
// box.
func (s *shell) failed(err error, restored bool) {
	s.warn(s.failure(err))
	var left string
	if restored { // all that is left to say once the conversation tells it
		left = s.Words.Say("shell.back_to_box")
	}
	s.notice.echoes(s.Words.Error(err), left)
}

// unsaved tells that no more of the conversation will come.
func (s *shell) unsaved() {
	s.msgs.expectNo()
	s.chat.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	s.chat.Apply(chat.Event{Type: chat.Queue})
	s.chat.Apply(chat.Event{Type: chat.Notice, Level: "error", Text: s.Words.Say("shell.unsaved")})
}

// timing reports whether something is running, whose time is to be drawn again.
func (s *shell) timing() bool {
	return s.msgs.showing() || s.summing.running || s.chat.Compacting || s.chat.Turn.Running && (!s.chat.Turn.Began.IsZero() ||
		slices.ContainsFunc(s.chat.Items[s.chat.Turn.Start:], func(it chat.Item) bool {
			return it.Kind == chat.KindTool && it.Open
		}))
}

// animates reports whether something moves on the screen: there is a turn that
// does not wait for the person, and the terminal is given colors.
func (s *shell) animates() bool {
	return !s.NoAnimation && !s.NoColor && s.asks.current == nil && (s.msgs.showing() || s.chat.Turn.Running || s.chat.Compacting || s.summing.running)
}

// readNews asks apart whether there is a new version, and then looks for what
// comes later: in that order, as both may ask for the releases.
func (s *shell) readNews() {
	u, later := s.Updates, s.Later
	if u == nil && later == nil {
		return
	}
	s.aside(func(ctx context.Context, back comeBack) {
		if u != nil {
			newer := u.Newer(ctx)
			back(drawn(func(s *shell) { s.installs.newer = newer }))
		}
		if later != nil {
			text := later(ctx)
			back(drawn(func(s *shell) { s.tellLater(text) }))
		}
	})
}

// tellLater shows in the chat the notice Later found, if any.
func (s *shell) tellLater(text string) {
	if text != "" {
		s.chat.Apply(chat.Event{Type: chat.Notice, Level: "warning", Text: text})
	}
}

// readSent reads apart the messages sent before, so that opening does not wait
// for them.
func (s *shell) readSent() {
	store := s.Sessions
	if store == nil {
		return
	}
	s.aside(func(_ context.Context, back comeBack) {
		sent, _ := store.Sent(input.Kept) // without them there is only what is sent now
		back(drawn(func(s *shell) { s.box.Remember(sent) }))
	})
}

// measure reads the size of the terminal and reports whether it changed.
func (s *shell) measure() bool {
	return s.resize(terminalSize(s.Screen))
}

// view is the conversation with what waits here added to its queue.
func (s *shell) view() render.View {
	now := time.Now()
	c := s.paced(s.chat, now)
	c.Compacting = c.Compacting || s.summing.running // also before the engine says so
	since := s.summing.seen(c.Compacting, now)
	c.Queue = s.msgs.queued(s.chat, c.Queue)
	s.fit()
	images, touched := s.box.Images()
	blind := len(images) > 0 && s.blind() && s.asks.current == nil
	hint := s.notice.text
	if hint == "" && blind { // for as long as it is so
		hint = s.Words.Say("shell.image.blind", "model", cmp.Or(s.names.of(s.model()), s.model()))
	}
	if hint == "" {
		hint = s.installs.ongoing(s.Words)
	}
	if hint == "" && s.installs.newer != "" {
		hint = s.Words.Say("shell.news", "version", s.installs.newer)
	}
	if s.leaving != nil {
		hint = s.Words.Say("shell.leave_hint")
	}
	typed, cursor := s.box.Shown()
	v := render.View{
		ModelName: s.names.of(s.chat.Model),
		Find:      s.find.view(),
		Words:     s.Words, Chat: c, Text: typed, Cursor: cursor,
		Width: s.cols, Height: s.rows, Mode: s.mode(), Trial: s.Trial, Hint: hint, Ask: s.askView(), Menu: s.menuView(), List: s.listView(), Pane: s.paneView(),
		Now: now, Title: s.heading, Project: s.Project, Branch: s.branch.name, Animate: s.animates(),
		NoRetry: s.noRetry(), SummingSince: since,
	}
	for i := range images {
		images[i].Unseen, images[i].CtrlVTaken = blind, s.Screen.TakesCtrlV()
	}
	if len(images) > 0 {
		images[opened(images, touched)].Opens = true
	}
	v.Images = images
	v.Editing = s.msgs.editedMark()
	if d, at, ok := s.msgs.sent(s.chat); ok {
		v.Sent = render.Sending{Text: d.Text, Images: shownImages(d), At: at}
	}
	for _, r := range s.recents.list {
		v.Recents.List = append(v.Recents.List, r.Recent)
	}
	v.Recents.Marked = s.recents.marked(v)
	return v
}

func (s *shell) paint() error {
	s.notice.hush(s.chat)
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
