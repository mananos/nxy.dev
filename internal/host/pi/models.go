package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// ErrNoModel is why a Session takes no message when the model it was asked for
// cannot be used: Pi would answer with another one. SetModel gets out of it.
var ErrNoModel = words.NewFault("pi.no_model")

// ErrNoImages is why a message with images is not taken: the model in use does
// not see them.
var ErrNoImages = words.NewFault("pi.no_images")

// piModel is what is read of a model as Pi describes it.
type piModel struct {
	Provider      string `json:"provider"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextWindow int    `json:"contextWindow"`
	// Reasoning says if it has thinking levels, nil if not told. In
	// ThinkingLevelMap a null level is one it does not have.
	Reasoning        *bool          `json:"reasoning"`
	ThinkingLevelMap map[string]any `json:"thinkingLevelMap"`
	// Input is what it takes, "text" or "image"; nil if not told.
	Input []string `json:"input"`
}

// seesImages says if the model takes images; nil if not told.
func (m piModel) seesImages() *bool {
	if m.Input == nil {
		return nil
	}
	sees := slices.Contains(m.Input, imageBlock)
	return &sees
}

// learn remembers if a model sees images, when Pi says it.
func (s *Session) learn(m piModel) {
	if sees := m.seesImages(); sees != nil {
		s.sees[m.Provider+"/"+m.ID] = *sees
	}
}

// thinkingLevels are the ones Pi knows, lowest first.
var thinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// levels are the ones the model has, by the rule of Pi: without reasoning only
// "off", and "xhigh" and "max" only if the model names them.
func (m piModel) levels() []string {
	switch {
	case m.Reasoning == nil:
		return nil
	case !*m.Reasoning:
		return []string{"off"}
	}
	var out []string
	for _, level := range thinkingLevels {
		mapped, named := m.ThinkingLevelMap[level]
		if named && mapped == nil || !named && (level == "xhigh" || level == "max") {
			continue
		}
		out = append(out, level)
	}
	return out
}

// callRequest is a command whose response the caller waits for.
type callRequest struct {
	cmd   command
	reply chan callResult
}

type callResult struct {
	r   envelope
	err error
}

// call is a callRequest that was written.
type call struct {
	callRequest
	timer *time.Timer
}

// Models lists the models Pi has configured.
func (s *Session) Models() ([]chat.ModelInfo, error) {
	r, err := s.call(command{Type: "get_available_models"})
	if err != nil {
		return nil, err
	}
	var out []chat.ModelInfo
	for _, m := range r.Data.Models {
		info := chat.ModelInfo{Provider: m.Provider, ID: m.ID, Name: m.Name, Efforts: m.levels(), Images: m.seesImages()}
		if m.ContextWindow > 0 {
			info.Window = &m.ContextWindow
		}
		out = append(out, info)
	}
	return out, nil
}

// SetModel changes the model of the conversation, also in the middle of a turn.
// It does not change the one Pi starts with.
func (s *Session) SetModel(provider, id string) error {
	_, err := s.call(command{Type: "set_model", Provider: provider, ModelID: id})
	return err
}

// Efforts lists the thinking levels of the model in use.
func (s *Session) Efforts() ([]string, error) {
	r, err := s.call(command{Type: "get_available_thinking_levels"})
	return r.Data.Levels, err
}

// SetEffort changes the thinking level. Pi takes the closest one the model has;
// the Effort event says which.
func (s *Session) SetEffort(level string) error {
	_, err := s.call(command{Type: "set_thinking_level", Level: level})
	return err
}

// Commands lists the commands Pi takes in a message: those of extensions,
// prompts and skills, without the ones of nxy.
func (s *Session) Commands() ([]chat.CommandInfo, error) {
	r, err := s.call(command{Type: "get_commands"})
	var out []chat.CommandInfo
	for _, c := range r.Data.Commands {
		if c.Name != permissionsCommand && c.Name != providersCommand {
			out = append(out, chat.CommandInfo{Name: c.Name, About: c.Description})
		}
	}
	return out, err
}

// Ready waits until the process is prepared to take messages, and says why it is
// not if it failed. It launches nothing.
func (s *Session) Ready() error {
	reply := make(chan error, 1)
	select {
	case s.readies <- reply:
	case <-s.quit:
		return ErrClosed
	case <-s.done:
		return ErrClosed
	}
	return <-reply // the loop answers every request it took
}

func (s *Session) call(c command) (envelope, error) {
	req := callRequest{cmd: c, reply: make(chan callResult, 1)}
	select {
	case s.calling <- req:
	case <-s.quit:
		return envelope{}, ErrClosed
	case <-s.done:
		return envelope{}, ErrClosed
	}
	res := <-req.reply // the loop answers every request it took
	return res.r, res.err
}

// request writes the command of a call, or keeps it until the process is ready.
func (s *Session) request(req callRequest) {
	if s.proc == nil {
		if err := s.launch(); err != nil {
			req.reply <- callResult{err: err}
			return
		}
	}
	if s.preparing || s.restarting != nil {
		s.waiting = append(s.waiting, req)
		return
	}
	if req.cmd.Type == "compact" {
		if err := s.refuses(); err != nil {
			req.reply <- callResult{err: err}
			return
		}
	}
	id := s.write(req.cmd)
	s.calls[id] = &call{callRequest: req, timer: s.deadline(id)}
}

// answered gives a call its response.
func (s *Session) answered(c *call, r envelope) {
	delete(s.calls, r.ID)
	c.timer.Stop()
	if !r.Success {
		kind, why := trouble(r.Error), r.Error
		if kind == chat.TroubleLogin {
			model := s.opts.Model
			if c.cmd.Provider != "" { // of set_model: the one that was asked for
				model = c.cmd.Provider + "/" + c.cmd.ModelID
			}
			why = withLogin(s.opts.Words, why, model)
		}
		said := words.NewFault("pi.change_refused", "why", why)
		if c.cmd.Type == "compact" {
			if s.stopping != nil { // however Pi says it, it was stopped
				c.reply <- callResult{err: ErrStopped}
				return
			}
			said = words.NewFault("pi.compaction_failed", "why", why)
		}
		no := &chat.Problem{Trouble: kind, Err: said}
		if c.cmd.Type == "set_model" { // it stays in the session, as a rejected message does
			s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: s.opts.Words.Error(no), Trouble: no.Trouble})
		}
		c.reply <- callResult{err: no}
		return
	}
	if c.cmd.Type == "set_model" {
		s.opts.Model = c.cmd.Provider + "/" + c.cmd.ModelID
		s.learn(piModel{Provider: c.cmd.Provider, ID: c.cmd.ModelID, Input: r.Data.Input})
		if s.missing != nil { // nothing of the state was reported: ask for it whole
			s.missing = nil
			if s.opts.Effort != "" { // it was not set on a model that was not to be used
				s.write(command{Type: "set_thinking_level", Level: s.opts.Effort})
			}
			s.proc.state = s.write(command{Type: "get_state"})
		} else {
			s.emit(chat.Event{Type: chat.Model, Model: s.opts.Model})
		}
	}
	if c.cmd.Type == "prompt" { // the only one called: the list of providers
		r.providers, s.listed = s.listed, ""
	}
	c.reply <- callResult{r: r}
}

// replacingMissing says that the model that was missing is being changed for
// another: the level Pi tells then is of that model, and must not take the place
// of the one asked for, which is set after it.
func (s *Session) replacingMissing() bool {
	if s.missing == nil {
		return false
	}
	for _, c := range s.calls {
		if c.cmd.Type == "set_model" {
			return true
		}
	}
	return false
}

// prepare starts on a new process what has to be done before its first message:
// seeing that it asks for permission, choosing the model and the effort, and
// then asking for its state.
func (s *Session) prepare() {
	s.preparing, s.missing, s.failed = true, nil, nil
	s.compaction = compaction{} // the new process says it again
	s.late = time.After(s.opts.prepare)
	s.step(command{Type: "get_commands"})
}

func (s *Session) prepareModel() {
	if s.opts.Model != "" {
		s.step(command{Type: "get_available_models"})
		return
	}
	s.prepareEffort()
}

func (s *Session) prepareEffort() {
	if s.opts.Effort != "" && s.missing == nil {
		s.step(command{Type: "set_thinking_level", Level: s.opts.Effort})
		return
	}
	s.prepareState()
}

func (s *Session) prepareState() {
	s.proc.stepID = ""
	s.proc.state = s.write(command{Type: "get_state"})
}

// step writes a command of the preparation.
func (s *Session) step(c command) {
	s.proc.doing, s.proc.stepID = c.Type, s.write(c)
}

// preparation takes the response to a step before get_state.
func (s *Session) preparation(r envelope) {
	switch s.proc.doing {
	case "get_commands":
		switch {
		case !r.Success:
			s.unguarded(errors.New(r.Error))
		case !guarded(r.Data.Commands):
			s.unguarded(words.NewFault("pi.extension.missing"))
		default:
			s.prepareModel()
		}
	case "get_available_models":
		i := slices.IndexFunc(r.Data.Models, func(m piModel) bool { return m.Provider+"/"+m.ID == s.opts.Model })
		switch {
		case !r.Success:
			s.noModel(trouble(r.Error), errors.New(r.Error))
		case i < 0:
			s.noModel(chat.TroubleOther, words.NewFault("pi.not_configured"))
		default:
			m := r.Data.Models[i]
			s.step(command{Type: "set_model", Provider: m.Provider, ModelID: m.ID})
			return
		}
		s.prepareEffort()
	case "set_model":
		if !r.Success {
			s.noModel(trouble(r.Error), errors.New(r.Error))
		}
		s.prepareEffort()
	default: // set_thinking_level
		s.prepareState()
	}
}

// noModel takes the kind of the failure, which is read only of what Pi said.
func (s *Session) noModel(kind chat.Trouble, why error) {
	// on two lines: a failure that says what to do gets no advice about sending a
	// message again, and none was sent
	s.missing = &chat.Problem{Trouble: kind, Err: fmt.Errorf("%w %s: %w.\n%w", ErrNoModel, s.opts.Model, why, words.NewFault("pi.choose_model"))}
}

// prepared lets go what waited for the process.
func (s *Session) prepared() {
	s.preparing, s.late = false, nil
	var no *chat.Problem
	if errors.As(s.missing, &no) {
		s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: s.opts.Words.Error(no), Trouble: no.Trouble})
	}
	for _, reply := range s.awaiting {
		reply <- s.missing
	}
	held, waiting := s.held, s.waiting
	s.awaiting, s.held, s.waiting = nil, nil, nil
	for _, req := range held {
		s.send(req)
	}
	for _, req := range waiting {
		s.request(req)
	}
}

// abandon fails what waits for the process: it will not answer it.
func (s *Session) abandon(err error) {
	s.dropWithdraw(err)
	if s.preparing {
		s.preparing, s.late, s.failed = false, nil, err
	}
	for _, reply := range s.awaiting {
		reply <- err
	}
	for _, req := range s.held {
		req.reply <- err
	}
	for _, req := range s.waiting {
		req.reply <- callResult{err: err}
	}
	s.awaiting, s.held, s.waiting = nil, nil, nil
	for id, c := range s.calls {
		delete(s.calls, id)
		c.timer.Stop()
		c.reply <- callResult{err: err}
	}
}

// unready gives up on a process that did not get ready in time.
func (s *Session) unready() {
	if len(s.asked) > 0 { // Pi waits for the person
		s.late = time.After(s.opts.prepare)
		return
	}
	s.destroy()
	s.drop(chat.Event{Type: chat.TurnEnded, Result: chat.Failed},
		&chat.Problem{Trouble: chat.TroubleCut, Err: explain(fmt.Errorf("%w: %w", ErrNoReply, words.NewFault("pi.not_started")))})
}

// context reports what get_session_stats says of the context.
func (s *Session) context(r envelope) {
	use := &chat.ContextUse{}
	if u := r.Data.ContextUsage; r.Success && u != nil {
		use.Used = u.Tokens
		if u.ContextWindow != nil && *u.ContextWindow > 0 {
			use.Window = u.ContextWindow
		}
	}
	// only with what Pi does with the model in use: that of another one says
	// nothing of this one
	if c := s.compaction; use.Window != nil && c.Enabled && c.Model == s.opts.Model {
		limit := max(*use.Window-c.Reserve, 0)
		use.Limit = &limit
	}
	s.emit(chat.Event{Type: chat.Context, Context: use})
}

// compactionStatus is the reserved key of the status the extension sends with
// what Pi does to sum up the conversation with the chosen model.
const compactionStatus = "nxy:compaction"

// compaction is that: Pi sums up once the context is over the window less
// Reserve.
type compaction struct {
	Model   string `json:"model"` // provider/id
	Reserve int    `json:"reserve"`
	Enabled bool   `json:"enabled"`
}

// summing takes it. What cannot be read leaves it not known.
func (s *Session) summing(status string) {
	var c compaction
	if json.Unmarshal([]byte(status), &c) != nil {
		c = compaction{}
	}
	s.compaction = c
}
