package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

const (
	replyTimeout = 30 * time.Second // for Pi to answer a command
	closeGrace   = 3 * time.Second  // for Pi to leave once its stdin closed
	drainGrace   = time.Second      // for the events left after Close to be read
)

// The ways Send fails besides Pi rejecting the message, to be told apart with
// errors.Is.
var (
	ErrClosed  = errors.New("la charla está cerrada")
	ErrNoReply = errors.New("Pi no contestó a tiempo")
	ErrStopped = errors.New("se frenó antes de que Pi aceptara el mensaje")
)

// ErrNoSession is why Open fails when the session file to go on with is not
// there: Pi would start an empty conversation in its path without saying so.
var ErrNoSession = errors.New("no está el archivo de sesión de Pi")

// Options is what a Session is opened with.
type Options struct {
	Dir     string   // folder Pi works in
	Model   string   // empty leaves Pi's
	Effort  string   // thinking level; empty leaves Pi's
	Session string   // session file to go on with; empty starts one
	Env     []string // added to the inherited environment

	// swapped by the tests
	argv    []string // instead of the located Pi
	timeout time.Duration
	grace   time.Duration // instead of stopGrace
}

// Session is a conversation with a Pi process, which is launched again if it
// dies. Its methods may be called from any goroutine.
type Session struct {
	sends   chan sendRequest
	stops   chan chan chat.Pending
	records chan incoming
	expired chan string
	answers chan answerRequest
	lapsed  chan *question
	quit    chan struct{} // closed by Close
	done    chan struct{} // closed once no process is left
	events  chan chat.Event
	closing sync.Once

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
	reported   string       // session file of the last Session event
}

type process struct {
	tree  *platform.Tree
	in    *outbox[[]byte]
	tr    translator
	state string // id of its get_state
}

// incoming is what the reader of a process tells the loop.
type incoming struct {
	from          *process
	line          []byte
	dropped, gone bool
}

type sendRequest struct {
	text  string
	reply chan error
}

// pending is a command waiting for its response.
type pending struct {
	reply chan error
	timer *time.Timer
	turns int // turns opened when it was sent
}

type command struct {
	ID                string `json:"id"`
	Type              string `json:"type"`
	Message           string `json:"message,omitempty"`
	StreamingBehavior string `json:"streamingBehavior,omitempty"`
}

// envelope is what is read of the records that are not events of the chat.
type envelope struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Data    struct {
		Disposition string `json:"disposition"`
		Model       *struct {
			Provider string `json:"provider"`
			ID       string `json:"id"`
		} `json:"model"`
		ThinkingLevel string   `json:"thinkingLevel"`
		SessionFile   string   `json:"sessionFile"`
		Steering      []string `json:"steering"` // of clear_queue
		FollowUp      []string `json:"followUp"`
	} `json:"data"`
}

// Open launches Pi in RPC mode. It does not wait for Pi to be ready: a failure
// to start shows up in the first Send. The caller must Close the Session.
// A session file that does not exist is ErrNoSession, and launches nothing.
func Open(o Options) (*Session, error) {
	if o.Session != "" {
		if _, err := os.Stat(o.Session); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNoSession, o.Session)
		}
	}
	if len(o.argv) == 0 {
		install, err := Locate()
		if err != nil {
			return nil, err
		}
		o.argv = install.Argv()
	}
	if o.grace == 0 {
		o.grace = stopGrace
	}
	if o.timeout == 0 {
		o.timeout = replyTimeout
	}
	s := &Session{
		sends:   make(chan sendRequest),
		stops:   make(chan chan chat.Pending),
		records: make(chan incoming, 64),
		expired: make(chan string),
		answers: make(chan answerRequest),
		lapsed:  make(chan *question),
		quit:    make(chan struct{}),
		done:    make(chan struct{}),
		events:  make(chan chat.Event),
		opts:    o,
		out:     newOutbox[chat.Event](),
		pending: map[string]*pending{},
	}
	if err := s.launch(); err != nil {
		return nil, err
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
// It returns once Pi accepted or rejected it.
func (s *Session) Send(text string) error {
	req := sendRequest{text: text, reply: make(chan error, 1)}
	select {
	case s.sends <- req:
	case <-s.quit:
		return ErrClosed
	case <-s.done:
		return ErrClosed
	}
	return <-req.reply // the loop answers every request it took
}

// Close asks Pi to leave, kills it if it does not, and waits for it. It can be
// repeated.
func (s *Session) Close() error {
	s.closing.Do(func() { close(s.quit) })
	<-s.done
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
		case reply := <-s.stops:
			s.stop(reply)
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
		case <-late:
			s.kill()
		case <-quit:
			quit = nil
			if s.proc != nil {
				s.proc.in.close()
				kill = time.After(closeGrace)
			}
		case <-kill:
			s.proc.tree.Kill()
		}
		s.stopIfDone()
	}
}

// launch starts a process and asks for its state.
func (s *Session) launch() error {
	argv := append(slices.Clone(s.opts.argv), "--mode", "rpc")
	for _, flag := range [][2]string{{"--model", s.opts.Model}, {"--thinking", s.opts.Effort}, {"--session", s.opts.Session}} {
		if flag[1] != "" {
			argv = append(argv, flag[0], flag[1])
		}
	}
	tree, err := platform.StartTree(platform.TreeSpec{Dir: s.opts.Dir, Argv: argv, Env: s.opts.Env})
	if err != nil {
		return fmt.Errorf("no pude lanzar Pi: %w", err)
	}
	p := &process{tree: tree, in: writeLines(tree.Stdin)}
	s.proc = p
	p.state = s.write(command{Type: "get_state"})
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
	line, _ := json.Marshal(c) // only strings: it cannot fail
	s.proc.in.push(append(line, '\n'))
	return c.ID
}

func (s *Session) send(req sendRequest) {
	if s.stopping != nil { // the process may be killed: it goes after the stop
		s.stopping.held = append(s.stopping.held, req)
		return
	}
	if s.proc == nil {
		if err := s.launch(); err != nil {
			req.reply <- err
			return
		}
	}
	c := command{Type: "prompt", Message: req.text, StreamingBehavior: "steer"}
	if s.compacting {
		c = command{Type: "steer", Message: req.text}
	}
	id := s.write(c)
	s.pending[id] = &pending{reply: req.reply, turns: s.turns, timer: time.AfterFunc(s.opts.timeout, func() {
		select {
		case s.expired <- id:
		case <-s.done:
		}
	})}
}

func (s *Session) expire(id string) {
	p := s.pending[id]
	switch {
	case p == nil:
	case len(s.asked) > 0, s.compacting: // Pi waits for the person, or compacts before answering
		p.timer.Reset(s.opts.timeout)
	default:
		s.resolve(id, ErrNoReply)
	}
}

func (s *Session) resolve(id string, err error) {
	if p := s.pending[id]; p != nil {
		delete(s.pending, id)
		p.timer.Stop()
		p.reply <- err
	}
}

func (s *Session) receive(in incoming, closing bool) {
	p := s.proc
	switch {
	case in.from != p: // of an earlier process
	case in.gone:
		s.gone(closing)
	case in.dropped:
		s.emit(lineTooLong())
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
			for _, e := range p.tr.translate(in.line) {
				s.emit(e)
			}
			// a turn that starts after the abort has to be told again
			if s.stopping != nil && r.Type == "agent_start" {
				s.write(command{Type: "abort"})
			}
		}
	}
}

func (s *Session) response(r envelope) {
	if s.stopping != nil && r.ID == s.stopping.clear {
		s.cleared(r)
		return
	}
	if r.ID == s.proc.state {
		if m := r.Data.Model; m != nil {
			s.opts.Model = m.Provider + "/" + m.ID
			s.emit(chat.Event{Type: chat.Model, Model: s.opts.Model})
		}
		if r.Data.ThinkingLevel != "" {
			s.emit(chat.Event{Type: chat.Effort, Effort: r.Data.ThinkingLevel})
		}
		if file := r.Data.SessionFile; file != "" {
			s.opts.Session = file
			if file != s.reported {
				s.reported = file
				s.emit(chat.Event{Type: chat.Session, Session: file})
			}
		}
		return
	}
	p := s.pending[r.ID]
	if p == nil {
		return
	}
	if !r.Success {
		s.resolve(r.ID, fmt.Errorf("Pi rechazó el mensaje: %s", r.Error))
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
	case chat.TurnEnded:
		if !s.running {
			return
		}
		s.cancelAsked() // the snapshot closes them: Pi has to know too
		s.running, s.compacting = false, false
		if s.stopping != nil { // however Pi ended it, it was stopped
			e.Result, e.Text = chat.Stopped, ""
		}
	case chat.Compacting:
		s.compacting = true
	case chat.Compacted:
		s.compacting = false
		for _, p := range s.pending { // the answer gets its whole time again
			p.timer.Reset(s.opts.timeout)
		}
	case chat.Queue:
		s.queue = chat.Pending{}
		if e.Queue != nil {
			s.queue = *e.Queue
		}
		// emptied by clear_queue itself: the stop keeps what there was
		if s.stopping != nil && queuedAny(s.queue) {
			s.stopping.queue = s.queue
		}
	case chat.Effort:
		s.opts.Effort = e.Effort
	}
	s.out.push(e)
}

// gone ends what the process that left had going. The next Send launches again.
func (s *Session) gone(closing bool) {
	p := s.proc
	s.proc = nil
	p.in.close()
	why := fmt.Sprintf("Pi se cayó (código %d)", p.tree.Exit())
	if tail := strings.TrimSpace(p.tree.Stderr()); tail != "" {
		why += ": " + tail
	}
	end := chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: why}
	err := errors.New(why)
	switch {
	case closing:
		end = chat.Event{Type: chat.TurnEnded, Result: chat.Stopped}
		err = ErrClosed
	case s.stopping != nil:
		err = ErrStopped // emit makes the turn a stopped one
	}
	s.drop(end, err)
	if s.stopping != nil {
		s.finishStop()
	}
}

// drop ends the turn and the messages of a process that is no more.
func (s *Session) drop(end chat.Event, err error) {
	if queuedAny(s.queue) { // its queue left with it
		s.emit(chat.Event{Type: chat.Queue})
	}
	s.cancelAsked() // there may be no turn to end
	s.emit(end)
	s.compacting = false
	for id := range s.pending {
		s.resolve(id, err)
	}
}

func queuedAny(q chat.Pending) bool { return len(q.Steering)+len(q.FollowUp) > 0 }
