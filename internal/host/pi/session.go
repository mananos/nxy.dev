package pi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	replyTimeout = 30 * time.Second // for Pi to answer a command
	closeGrace   = 3 * time.Second  // for Pi to leave once its stdin closed
	drainGrace   = time.Second      // for the events left after Close to be read
)

// noCurrentDir keeps Windows from running a program of the folder of a process
// before the one of PATH.
const noCurrentDir = "NoDefaultCurrentDirectoryInExePath=1"

// briefVar is how the extension is given Options.Brief.
const briefVar = "NXY_BRIEF"

// The ways Send fails besides Pi rejecting the message, to be told apart with
// errors.Is.
var (
	ErrClosed  = words.NewFault("pi.closed")
	ErrNoReply = words.NewFault("pi.no_reply")
	ErrStopped = words.NewFault("pi.stopped")
)

// ErrNoSession is why Open fails when the session file to go on with is not
// there: Pi would start an empty conversation in its path without saying so.
var ErrNoSession = words.NewFault("pi.no_session")

// Options is what a Session is opened with.
type Options struct {
	Dir     string   // folder Pi works in
	Model   string   // empty leaves Pi's
	Effort  string   // thinking level; empty leaves Pi's
	Session string   // session file to go on with; empty starts one
	Env     []string // added to the inherited environment
	// Mode is how much is asked about; empty is chat.ModeManual.
	Mode  chat.Mode
	NoWeb bool // without the tools that search and read the web
	// Unattended is without a terminal: nobody could answer the page of review
	// of a search, so it is never opened.
	Unattended bool
	// Searchers keeps the yes to search the web; nil keeps none.
	Searchers Searchers
	// Searcher is the one every search goes to, and to no other; empty or one
	// that is not known leaves it to the extension, which may change to another.
	Searcher string
	// Brief is what the chat knows from the start: the extension puts it in the
	// prompt, the same in every Pi of the Session.
	Brief string
	// Trust says if Pi loads what the folder brings; nil leaves it to what Pi
	// has decided.
	Trust *bool
	// Memory is what the tools of the memory work on; nil leaves Pi without them.
	Memory Memory
	// Trim says if the long output of a command reaches the model trimmed. It is
	// asked at each output, aside; nil trims.
	Trim func() bool
	// Condense cuts a long output with a filter made by someone else; nil leaves
	// it to nxy alone. It is called aside and never changes the command.
	Condense func(filter, output string) (string, bool)
	// Locator is what nxy_locate searches with; nil leaves it unable to.
	Locator Locator
	// Said is what the person said in the conversation that is gone on with: their
	// messages as they wrote them, their answers and what they refused.
	Said []chat.Said
	// Outputs are the whole of those of the conversation that is gone on with
	// which the model got trimmed, for nxy_output.
	Outputs []chat.Kept
	// Words are of the language of what the events say; nil is English.
	Words *words.Words
	// Told is shared by the Sessions that say a thing only once among them; nil
	// leaves it to this one.
	Told *Told
	// CheckLogin runs the controls of the providers that have their own while Pi
	// starts, so that Preflight does not add their time to the one of Pi.
	CheckLogin bool
	// Install is the Pi already found; nil looks for it.
	Install *Install

	// swapped by the tests
	argv    []string // instead of the located Pi
	timeout time.Duration
	grace   time.Duration // instead of stopGrace
	prepare time.Duration // for a launched Pi to be ready
	seek    time.Duration // for a search of places
	// noSavers opens without the tools that spend less: the "before" of the measure.
	noSavers bool
	// extension is loaded instead of the one of permissions
	extension []byte
}

// Session is a conversation with a Pi process, which is launched again if it
// dies. Its methods may be called from any goroutine.
type Session struct {
	sends chan sendRequest
	stops chan chan chat.Pending
	takes chan withdrawRequest
	// withdraws is held by the Withdraw under way
	withdraws sync.Mutex
	restarts  chan chan error
	records   chan incoming
	expired   chan string
	answers   chan answerRequest
	lapsed    chan *question
	modes     chan chat.Mode
	// memorized brings the operations of the memory, done aside; remembering
	// counts those under way
	memorized   chan remembered
	remembering sync.WaitGroup
	// trimmed brings the outputs of commands looked at aside
	trimmed chan trimDone
	calling chan callRequest
	readies chan chan error
	quit    chan struct{} // closed by Close
	done    chan struct{} // closed once no process is left
	events  chan chat.Event
	closing sync.Once

	// Of the controls of the providers that have their own. closed ends with
	// Close; atOpen are the ones started by Open, which alone writes it and
	// stopControls, and is nil without CheckLogin.
	closed   context.Context
	cancel   context.CancelFunc
	controls sync.WaitGroup
	// reading is held by the read of the providers under way: Pi says the list
	// apart from its response, so two at once would take each other's.
	reading      sync.Mutex
	atOpen       map[string]*signInCheck
	stopControls context.CancelFunc

	// Owned by the loop goroutine.
	opts       Options // Model, Effort and Session follow what Pi reports
	out        *outbox[chat.Event]
	proc       *process // nil while there is none
	pending    map[string]*pending
	lastID     int
	turns      int // turns opened so far
	running    bool
	compacting bool         // Pi rejects prompt, so steer is used
	asked      []*question  // the open ones; deadlines wait while there is any
	queue      chat.Pending // the messages Pi holds
	stopping   *stopping    // nil unless a Stop is under way
	restarting *restarting  // nil unless a Restart is under way
	// withdrawing is nil unless a Withdraw is under way
	withdrawing *withdrawal
	reported    string // session file of the last Session event
	webTold     bool   // that the search of the web did not load was said
	// webWhy is why it did not load, also read by WebFailure
	webWhy atomic.Pointer[string]
	calls  map[string]*call
	web    webSeen
	// fixed are the searchers of the searches under way that go to no other.
	fixed  map[string]string
	grants grants // what was allowed for the whole Session
	said   said   // what the person wrote or chose
	// Of the review of Auto. modelSaid is the last text of the model, reviews
	// those that wait by their id, unpaid those whose spend did not come yet, and
	// underway the edits and commands let run that did not end.
	modelSaid   string
	reviews     map[string]*underReview
	reviewsSent int
	unpaid      map[string]bool
	underway    map[string]permissionRequest
	// blocked are the calls nxy blocked and that did not end yet, with what is
	// told of those of the web
	blocked map[string]*chat.Web
	// written are the lines of the writes let run and that did not end yet
	written map[string]edit
	stuck   stuck // the steps of the turn that repeat
	// cuts are the outputs trimmed of the steps that did not end yet; outputs
	// keeps the whole of the trimmed ones for nxy_output
	cuts    map[string]*cutOutput
	outputs keptOutputs
	// located are the places found of the steps that did not end yet
	located  map[string][]chat.Place
	home     string // folder of nxy
	provider string // of the last Model event
	// sees says of each model, by provider/id, if it takes images; one Pi did
	// not tell of is not there.
	sees map[string]bool
	// limit is the one the provider told of and that is still to be said; nil if
	// none.
	limit *limitNote
	// Of the limits of the plan: the last ones told, and the warnings of the provider held for the end of the
	// turn, in case its headers come.
	planLimits *chat.PlanLimits
	warnings   []limitNote
	listed     string // the providers Pi told, until the response of who asked
	// compaction is the last one the extension told; zero if none
	compaction compaction

	// Of the preparation of the process, and what waits for its end.
	preparing bool
	late      <-chan time.Time // the deadline of the preparation
	failed    error            // why the process did not get ready
	missing   error            // why the model asked for cannot be used
	held      []sendRequest
	waiting   []callRequest
	awaiting  []chan error // the Ready calls
}

type process struct {
	tree *platform.Tree
	in   *outbox[[]byte]
	tr   translator
	// extension is the file of the extension of permissions it was given.
	extension string
	// stepID and doing are the command of the preparation that goes before
	// get_state.
	stepID, doing string
	state         string // id of its get_state
	stats         string // id of its last get_session_stats
}

// incoming is what the reader of a process tells the loop.
type incoming struct {
	from          *process
	line          []byte
	dropped, gone bool
}

type sendRequest struct {
	later  bool // it waits for the running turn to end
	text   string
	images []chat.Image
	reply  chan error
}

// pending is a command waiting for its response.
type pending struct {
	reply chan error
	timer *time.Timer
	turns int // turns opened when it was sent
	// sent is its entry in the translator of the process, if it has images.
	sent *sentMessage
	// said is the same message among those that wait to be delivered.
	said *sentWords
}

type command struct {
	ID                string `json:"id"`
	Type              string `json:"type"`
	Message           string `json:"message,omitempty"`
	StreamingBehavior string `json:"streamingBehavior,omitempty"`
	Provider          string `json:"provider,omitempty"`
	ModelID           string `json:"modelId,omitempty"`
	Level             string `json:"level,omitempty"`
	// CustomInstructions is what a summary is to take care of.
	CustomInstructions string    `json:"customInstructions,omitempty"`
	Images             []piImage `json:"images,omitempty"`
}

// piImage is an image as Pi takes it in a message.
type piImage struct {
	Type     string `json:"type"`
	Data     []byte `json:"data"` // in base64
	MimeType string `json:"mimeType"`
}

// envelope is what is read of the records that are not events of the chat.
type envelope struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Success bool   `json:"success"`
	Error   string `json:"error"`
	// providers is the status that came before the response of the command of
	// the providers.
	providers string
	Data      struct {
		Disposition string   `json:"disposition"`
		Model       *piModel `json:"model"`
		// Input is of set_model, whose data is the model itself.
		Input         []string    `json:"input"`
		ThinkingLevel string      `json:"thinkingLevel"`
		SessionFile   string      `json:"sessionFile"`
		Steering      []string    `json:"steering"` // of clear_queue
		FollowUp      []string    `json:"followUp"`
		Models        []piModel   `json:"models"`
		Levels        []string    `json:"levels"`
		Commands      []piCommand `json:"commands"`
		ContextUsage  *struct {
			Tokens        *int `json:"tokens"` // null right after a compaction
			ContextWindow *int `json:"contextWindow"`
		} `json:"contextUsage"`
	} `json:"data"`
}

// Open launches Pi in RPC mode. It does not wait for Pi to be ready: a failure
// to start shows up in Ready and in the first Send. The caller must Close the Session.
// A session file that does not exist is ErrNoSession, and launches nothing.
func Open(o Options) (*Session, error) {
	if o.Session != "" {
		if _, err := os.Stat(o.Session); errors.Is(err, fs.ErrNotExist) {
			return nil, explain(fmt.Errorf("%w: %s", ErrNoSession, o.Session))
		}
	}
	if len(o.argv) == 0 {
		if o.Install == nil {
			install, err := Locate()
			if err != nil {
				return nil, notInstalled(err)
			}
			o.Install = &install
		}
		o.argv = o.Install.Argv()
	}
	if o.Words == nil {
		o.Words = words.New("")
	}
	if o.Told == nil {
		o.Told = &Told{}
	}
	if o.grace == 0 {
		o.grace = stopGrace
	}
	if o.timeout == 0 {
		o.timeout = replyTimeout
	}
	if o.seek == 0 {
		o.seek = replyTimeout
	}
	if o.prepare == 0 {
		o.prepare = replyTimeout
	}
	if o.extension == nil {
		o.extension = extensionSource
	}
	s := &Session{
		memorized: make(chan remembered),
		trimmed:   make(chan trimDone),
		grants:    grants{mode: o.Mode, dir: o.Dir},
		sends:     make(chan sendRequest),
		stops:     make(chan chan chat.Pending),
		takes:     make(chan withdrawRequest),
		restarts:  make(chan chan error),
		records:   make(chan incoming, 64),
		expired:   make(chan string),
		answers:   make(chan answerRequest),
		lapsed:    make(chan *question),
		modes:     make(chan chat.Mode),
		calling:   make(chan callRequest),
		readies:   make(chan chan error),
		calls:     map[string]*call{},
		quit:      make(chan struct{}),
		done:      make(chan struct{}),
		events:    make(chan chat.Event),
		opts:      o,
		out:       newOutbox[chat.Event](),
		pending:   map[string]*pending{},
		sees:      map[string]bool{},
	}
	for _, h := range o.Said {
		s.said.heard = append(s.said.heard, heard{text: h.Text, about: h.About, refused: h.Refused})
	}
	for _, k := range o.Outputs {
		s.outputs.add(k.ID, k.Text)
	}
	if err := s.launch(); err != nil {
		return nil, err
	}
	s.closed, s.cancel = context.WithCancel(context.Background())
	s.stopControls = func() {}
	if o.CheckLogin {
		s.startControls(s.home) // here and not in launch: once
	}
	abandon := make(chan struct{})
	go func() {
		defer close(s.events)
		s.out.drain(func(e chat.Event) bool {
			select {
			case s.events <- e:
				return true
			case <-abandon:
				return false
			}
		})
	}()
	go func() {
		s.loop()
		s.out.close()
		time.AfterFunc(drainGrace, func() { close(abandon) })
		close(s.done)
	}()
	return s, nil
}

// Events is what happens in the conversation. It is closed after Close; not
// reading it holds back neither Pi nor the other methods.
func (s *Session) Events() <-chan chat.Event { return s.events }

// Send gives Pi a message: it starts a turn, or is queued in the running one.
// It waits for Pi to be ready and returns once Pi accepted or rejected it.
// Images go with it in the order of their tags; to a model known not to see them
// nothing is written, and it is ErrNoImages.
func (s *Session) Send(text string, images ...chat.Image) error {
	return s.give(sendRequest{text: text, images: images})
}

// SendLater is Send for a message that waits for the running turn to end instead
// of going into it; with no turn it starts one all the same.
func (s *Session) SendLater(text string, images ...chat.Image) error {
	return s.give(sendRequest{text: text, images: images, later: true})
}

func (s *Session) give(req sendRequest) error {
	req.reply = make(chan error, 1)
	select {
	case s.sends <- req:
	case <-s.quit:
		return ErrClosed
	case <-s.done:
		return ErrClosed
	}
	return <-req.reply // the loop answers every request it took
}

// SetMode changes how much is asked about, from the next tool on, also in the
// middle of a turn and in a Pi that is launched again. A question already open
// stays.
func (s *Session) SetMode(m chat.Mode) error {
	select {
	case s.modes <- m: // the loop applies it before it takes anything else
		return nil
	case <-s.quit:
		return ErrClosed
	case <-s.done:
		return ErrClosed
	}
}

// Close asks Pi to leave, kills it if it does not, and waits for it and for the
// controls of the providers. It can be repeated.
func (s *Session) Close() error {
	s.closing.Do(func() {
		close(s.quit)
		s.cancel()
	})
	<-s.done
	s.controls.Wait()
	s.remembering.Wait() // what the person said yes to ends up saved
	// the control of a read of the providers runs in the goroutine of who asked
	s.reading.Lock()
	defer s.reading.Unlock()
	return nil
}

// loop is the only goroutine that touches the state.
func (s *Session) loop() {
	quit := s.quit
	var kill <-chan time.Time
	for {
		if quit == nil && s.proc == nil {
			return
		}
		var leaving <-chan time.Time
		if s.restarting != nil {
			leaving = s.restarting.late
		}
		var late <-chan time.Time
		if s.stopping != nil {
			late = s.stopping.late
		}
		select {
		case req := <-s.sends:
			if quit == nil {
				req.reply <- ErrClosed
				continue
			}
			s.send(req)
		case reply := <-s.restarts:
			if quit == nil {
				reply <- ErrClosed
				continue
			}
			s.restart(reply)
		case <-leaving:
			s.proc.tree.Kill()
		case reply := <-s.stops:
			s.stop(reply)
		case req := <-s.takes:
			if quit == nil {
				req.reply <- withdrawn{err: ErrClosed}
				continue
			}
			s.take(req)
		case in := <-s.records:
			s.receive(in, quit == nil)
		case id := <-s.expired:
			s.expire(id)
		case req := <-s.answers:
			if quit == nil {
				req.reply <- ErrClosed
				continue
			}
			s.answer(req)
		case q := <-s.lapsed:
			s.lapse(q)
		case m := <-s.modes:
			s.grants.mode = m
		case done := <-s.memorized:
			if done.from == s.proc { // one that is gone waits for nothing
				s.found(done)
				s.tell(done.id, done.reply)
			}
		case done := <-s.trimmed:
			if done.from == s.proc {
				s.shortened(done)
			}
		case req := <-s.calling:
			if quit == nil {
				req.reply <- callResult{err: ErrClosed}
				continue
			}
			s.request(req)
		case reply := <-s.readies:
			switch {
			case quit == nil:
				reply <- ErrClosed
			case s.preparing, s.restarting != nil:
				s.awaiting = append(s.awaiting, reply)
			default:
				reply <- cmp.Or(s.failed, s.missing)
			}
		case <-s.late:
			s.unready()
		case <-late:
			s.kill()
		case <-quit:
			quit = nil
			s.abandon(ErrClosed)
			if s.proc != nil {
				s.proc.in.close()
				kill = time.After(closeGrace)
			}
		case <-kill:
			s.proc.tree.Kill()
		}
		s.advance()
		s.stopIfDone()
	}
}

// launch starts a process and begins to prepare it. The model and the effort
// are not flags: Pi ends on a model it does not know.
func (s *Session) launch() error {
	extension, err := writeExtension(s.opts.extension)
	if err != nil {
		return noPermissions(words.NewFault("pi.extension.unwritten").Because(err))
	}
	// the extension was written in the folder of nxy: <home>/pi/<sum>/nxy.ts
	s.home = filepath.Dir(filepath.Dir(filepath.Dir(extension)))
	argv := append(slices.Clone(s.opts.argv), "--mode", "rpc", "--extension", extension)
	webArgs, webEnv := s.webLaunch()
	argv = append(argv, webArgs...)
	for _, file := range ownExtensions(s.opts.Env) {
		argv = append(argv, "--extension", file)
	}
	if s.opts.Session != "" {
		argv = append(argv, "--session", s.opts.Session)
	}
	if trust := s.opts.Trust; trust != nil && *trust {
		argv = append(argv, "--approve")
	} else if trust != nil {
		argv = append(argv, "--no-approve")
	}
	// on Windows a bare name is looked for in the folder of the child before
	// PATH: without this a rg.exe or fd.exe of the project would run unasked
	env := append(slices.Clone(s.opts.Env), providersVar+"="+providerEnv(s.home), limitsVar+"="+limitsEnv(),
		wordsVar+"="+extensionWords(s.opts.Words), noCurrentDir,
		// a variable cannot hold a NUL: Pi would not start
		briefVar+"="+strings.ReplaceAll(s.opts.Brief, "\x00", ""), toolsVar+"="+s.toolsValue())
	env = append(env, webEnv...)
	tree, err := platform.StartTree(platform.TreeSpec{Dir: s.opts.Dir, Argv: argv, Env: env})
	if err != nil {
		return words.NewFault("pi.launch").Because(err)
	}
	p := &process{tree: tree, in: writeLines(tree.Stdin), extension: extension}
	p.tr.words = s.opts.Words
	s.proc = p
	s.said.waiting = nil // what an earlier one held is lost
	s.reviews, s.unpaid, s.underway, s.cuts, s.located = nil, nil, nil, nil, nil
	s.prepare()
	go s.read(p)
	return nil
}

// read passes on the records of a process and then that it is gone. The loop
// keeps receiving while there is a process, so it never stays blocked.
func (s *Session) read(p *process) {
	tell := func(in incoming) {
		in.from = p
		select {
		case s.records <- in:
		case <-s.done:
		}
	}
	_ = readLines(p.tree.Stdout,
		func(line []byte) { tell(incoming{line: slices.Clone(line)}) },
		func() { tell(incoming{dropped: true}) })
	select {
	case <-p.tree.Done:
	case <-time.After(closeGrace): // alive without a stdout: of no use
		p.tree.Kill()
		<-p.tree.Done
	}
	tell(incoming{gone: true})
}

// write sends a command to the process and returns the id it gave it.
func (s *Session) write(c command) string {
	s.lastID++
	c.ID = strconv.Itoa(s.lastID)
	line, _ := json.Marshal(c) // only strings and bytes: it cannot fail
	s.proc.in.push(append(line, '\n'))
	return c.ID
}

func (s *Session) send(req sendRequest) {
	s.web.told(req.text)   // what the person wrote is read without asking
	if s.stopping != nil { // the process may be killed: it goes after the stop
		s.stopping.held = append(s.stopping.held, req)
		return
	}
	if w := s.withdrawing; w != nil { // it goes after what is put back
		w.held = append(w.held, req)
		return
	}
	if s.proc == nil {
		if err := s.launch(); err != nil {
			req.reply <- err
			return
		}
	}
	if s.preparing || s.restarting != nil {
		s.held = append(s.held, req)
		return
	}
	if s.missing != nil {
		req.reply <- s.missing
		return
	}
	if len(req.images) > 0 {
		if sees, known := s.sees[s.opts.Model]; known && !sees {
			req.reply <- ErrNoImages
			return
		}
	}
	var sent *sentMessage
	if len(req.images) > 0 {
		sent = s.proc.tr.expect(req.text, req.images)
	}
	words := s.said.expect(req.text)
	id := s.write(messageCommand(req.text, req.later, s.compacting, req.images))
	s.pending[id] = &pending{reply: req.reply, turns: s.turns, timer: s.deadline(id), sent: sent, said: words}
}

// messageCommand is the one that gives Pi a message: it starts a turn or is
// queued in the running one, and with queued it is only put in the queue.
func messageCommand(text string, later, queued bool, images []chat.Image) command {
	behavior, only := "steer", "steer"
	if later {
		behavior, only = "followUp", "follow_up"
	}
	c := command{Type: "prompt", Message: text, StreamingBehavior: behavior}
	if queued {
		c = command{Type: only, Message: text}
	}
	for _, i := range images {
		c.Images = append(c.Images, piImage{Type: imageBlock, Data: i.Data, MimeType: i.Type})
	}
	return c
}

// deadline is the time Pi has to answer the command with that id.
func (s *Session) deadline(id string) *time.Timer {
	return time.AfterFunc(s.opts.timeout, func() {
		select {
		case s.expired <- id:
		case <-s.done:
		}
	})
}

func (s *Session) expire(id string) {
	p, c := s.pending[id], s.calls[id]
	wait := len(s.asked) > 0 || s.compacting // Pi waits for the person, or compacts before answering
	w := s.withdrawing
	switch {
	case w != nil && w.id == id && wait:
		w.timer.Reset(s.opts.timeout)
	case w != nil && w.id == id:
		s.lateWithdraw()
	case p != nil && wait:
		p.timer.Reset(s.opts.timeout)
	case p != nil:
		s.resolve(id, explain(ErrNoReply))
	case c != nil && wait:
		c.timer.Reset(s.opts.timeout)
	case c != nil:
		delete(s.calls, id)
		c.reply <- callResult{err: explain(ErrNoReply)}
	}
}

func (s *Session) resolve(id string, err error) {
	if p := s.pending[id]; p != nil {
		delete(s.pending, id)
		p.timer.Stop()
		s.flushLimit() // before who sent it goes on
		p.reply <- err
	}
}

func (s *Session) receive(in incoming, closing bool) {
	p := s.proc
	switch {
	case in.from != p: // of an earlier process
	case s.restarting != nil: // what one that is leaving says is not told
		if in.gone {
			s.restarted(closing)
		}
	case in.gone:
		s.gone(closing)
	case in.dropped:
		s.emit(lineTooLong(s.opts.Words))
	default:
		var r envelope
		// a field of another shape leaves the rest of the envelope readable
		_ = json.Unmarshal(in.line, &r)
		switch r.Type {
		case "response":
			s.response(r)
		case "extension_ui_request":
			s.extensionUI(in.line)
		default:
			ended := false
			for _, e := range p.tr.translate(in.line) {
				if e.Type == chat.Effort && (s.preparing || s.replacingMissing()) {
					continue // of a step: get_state says where it ends
				}
				ended = ended || e.Type == chat.TurnEnded || e.Type == chat.Compacted
				if web, blocked := s.blocked[e.ID]; blocked && e.Type == chat.ToolEnded {
					e.Blocked, e.Web = true, web
					delete(s.blocked, e.ID) // Pi repeats the ids of calls
				}
				if e.Type == chat.ToolEnded {
					if n, ok := s.written[e.ID]; ok && !e.Failed {
						e.Lines, e.Changes = n.lines, n.changes
					}
					delete(s.written, e.ID)
					// the person gets the whole of what the model got trimmed
					if c := s.cuts[e.ID]; c != nil {
						e.Text, e.Output = c.whole, &c.lines
						delete(s.cuts, e.ID)
					}
					// a search of places shows them, and how many
					if at, ok := s.located[e.ID]; ok {
						if !e.Failed {
							n := len(at)
							e.Places, e.Count = at, &n
						}
						delete(s.located, e.ID)
					}
					s.markFixed(&e)
					s.web.ended(e.ID, e.Text, e.Failed)
					s.stuck.end(e.ID, e.Failed, e.Text)
					delete(s.underway, e.ID)
					// what fails while stopping was cut short: it stays open, and
					// the end of the turn cancels it
					if s.stopping != nil && e.Failed && !e.Blocked {
						e = chat.Event{Type: chat.ToolOutput, ID: e.ID, Text: e.Text}
					}
				}
				s.emit(e)
			}
			if ended { // the context changed
				p.stats = s.write(command{Type: "get_session_stats"})
			}
			// a turn or a summary that starts after the abort has to be told again
			if s.stopping != nil && (r.Type == "agent_start" || r.Type == "compaction_start") {
				s.write(command{Type: "abort"})
			}
		}
	}
}

func (s *Session) response(r envelope) {
	if m := r.Data.Model; m != nil {
		s.learn(*m)
	}
	for _, m := range r.Data.Models {
		s.learn(m)
	}
	if s.stopping != nil && r.ID == s.stopping.clear {
		s.cleared(r)
		return
	}
	if w := s.withdrawing; w != nil && r.ID == w.id {
		s.withdrawResponse(r)
		return
	}
	switch {
	case s.preparing && r.ID == s.proc.stepID:
		s.preparation(r)
		return
	case r.ID == s.proc.stats:
		s.context(r)
		return
	case s.calls[r.ID] != nil:
		s.answered(s.calls[r.ID], r)
		return
	}
	if r.ID == s.proc.state {
		// without the model asked for, what Pi has is not of this conversation
		if m := r.Data.Model; m != nil && s.missing == nil {
			s.opts.Model = m.Provider + "/" + m.ID
			s.emit(chat.Event{Type: chat.Model, Model: s.opts.Model})
		}
		if r.Data.ThinkingLevel != "" && s.missing == nil {
			s.opts.Effort = r.Data.ThinkingLevel
			s.emit(chat.Event{Type: chat.Effort, Effort: r.Data.ThinkingLevel})
		}
		if file := r.Data.SessionFile; file != "" {
			s.opts.Session = file
			if file != s.reported {
				s.reported = file
				s.emit(chat.Event{Type: chat.Session, Session: file})
			}
		}
		if s.preparing {
			s.prepared()
		}
		return
	}
	p := s.pending[r.ID]
	if p == nil {
		return
	}
	// no message of the person will come of one Pi rejected or took for itself
	if !r.Success || r.Data.Disposition == "handled" {
		s.proc.tr.forget(p.sent)
		s.said.forget(p.said)
	}
	if !r.Success {
		kind, why := trouble(r.Error), r.Error
		held := s.takeLimit()
		if t, text, ok := s.limitFailure(kind, why, held); ok {
			kind, why = t, text
		} else if held != nil {
			s.sayLimit(*held)
		}
		if kind == chat.TroubleLogin {
			why = withLogin(s.opts.Words, why, s.opts.Model)
		}
		no := &chat.Problem{Trouble: kind, Err: words.NewFault("pi.rejected", "why", why)}
		// an event too: a rejected message stays in the session with its kind
		s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: s.opts.Words.Error(no), Trouble: no.Trouble})
		s.resolve(r.ID, no)
		return
	}
	// A turn opened since it was sent is the one of this message, even if it
	// already ended: opening another would never be closed.
	if r.Data.Disposition == "started" && s.turns == p.turns {
		s.emit(chat.Event{Type: chat.TurnStarted})
	}
	s.resolve(r.ID, nil)
}

// emit keeps the state up with an event and queues it, unless it repeats the
// start or the end of a turn.
func (s *Session) emit(e chat.Event) {
	switch e.Type {
	case chat.TurnStarted:
		if s.running {
			return
		}
		s.running = true
		s.turns++
		s.stuck = stuck{}
		s.underway, s.cuts, s.located = nil, nil, nil
	case chat.TurnEnded:
		if !s.running {
			return
		}
		s.cancelAsked() // the snapshot closes them: Pi has to know too
		s.running, s.compacting = false, false
		s.reviews = nil        // no call of the turn is left to run
		if s.stopping != nil { // however Pi ended it, it was stopped
			e.Result, e.Text, e.Trouble = chat.Stopped, "", ""
		}
		s.limitEnded(&e)
	case chat.Compacting:
		s.compacting = true
		s.stuck = stuck{} // the model will not remember what it tried
	case chat.Compacted:
		s.compacting = false
		for _, p := range s.pending { // the answer gets its whole time again
			p.timer.Reset(s.opts.timeout)
		}
		for _, c := range s.calls {
			c.timer.Reset(s.opts.timeout)
		}
	case chat.Queue:
		s.queue = chat.Pending{}
		if e.Queue != nil {
			s.queue = *e.Queue
		}
		s.said.queued(s.queue)
		// emptied by clear_queue itself: the stop keeps what there was
		if s.stopping != nil && !s.stopping.kept && queuedAny(s.queue) {
			s.stopping.queue = s.queue
		}
		if w := s.withdrawing; w != nil && w.id != "" {
			return // of the middle of it: the one it ends with is told
		}
	case chat.User:
		s.stuck = stuck{} // with something new from the person
		e.Person = s.said.delivered(e.Text)
		if w := s.withdrawing; w != nil && w.cleared {
			s.delivered(e.Text)
		}
	case chat.Effort:
		s.opts.Effort = e.Effort
	case chat.Text:
		if e.Text != "" {
			s.modelSaid = e.Text
		}
	}
	if e.Trouble == chat.TroubleLogin {
		e.Text = withLogin(s.opts.Words, e.Text, s.opts.Model)
	}
	s.out.push(e)
	if e.Type == chat.Model {
		s.provider = providerOf(e.Model)
	}
}

// gone ends what the process that left had going. The next Send launches again.
func (s *Session) gone(closing bool) {
	p := s.proc
	s.proc = nil
	p.in.close()
	var why error = words.NewFault("pi.crashed", "code", p.tree.Exit())
	tail := strings.TrimSpace(p.tree.Stderr())
	if tail != "" {
		why = fmt.Errorf("%w: %s", why, tail)
	}
	end := chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: s.opts.Words.Error(why), Trouble: chat.TroubleCut}
	var err error = &chat.Problem{Trouble: chat.TroubleCut, Err: why}
	switch {
	case closing:
		end = chat.Event{Type: chat.TurnEnded, Result: chat.Stopped}
		err = ErrClosed
	case s.stopping != nil:
		err = ErrStopped // emit makes the turn a stopped one
	// Pi ends on an extension it cannot load, naming its file; the folder is
	// enough to know it, however Pi writes the path
	case s.preparing && strings.Contains(tail, filepath.Base(filepath.Dir(p.extension))):
		err = noPermissions(why)
		end.Trouble = chat.TroubleOther
		s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: s.opts.Words.Error(err), Trouble: chat.TroubleOther})
	}
	s.drop(end, err)
	if s.stopping != nil {
		s.finishStop()
	}
}

// drop ends the turn and the messages of a process that is no more.
func (s *Session) drop(end chat.Event, err error) {
	hidden := s.dropWithdraw(err)
	if hidden || queuedAny(s.queue) { // its queue left with it
		s.emit(chat.Event{Type: chat.Queue})
	}
	s.cancelAsked() // there may be no turn to end
	s.emit(end)
	if s.compacting { // without a turn, its end did not close it
		s.emit(chat.Event{Type: chat.Compacted, Failed: true})
	}
	for id := range s.pending {
		s.resolve(id, err)
	}
	s.abandon(err)
}

func queuedAny(q chat.Pending) bool { return len(q.Steering)+len(q.FollowUp) > 0 }
