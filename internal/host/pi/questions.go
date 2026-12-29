package pi

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// ErrNoQuestion is how Answer fails for a question that is not open: unknown,
// answered, timed out or cancelled.
var ErrNoQuestion = words.NewFault("pi.no_question")

// uiRequest is an extension_ui_request. Pi waits for an answer to the four
// kinds of question; the other methods expect none.
type uiRequest struct {
	ID          string   `json:"id"`
	Method      string   `json:"method"`
	Title       string   `json:"title"`
	Message     string   `json:"message"`
	Options     []string `json:"options"`
	Placeholder string   `json:"placeholder"`
	Prefill     string   `json:"prefill"`
	Timeout     int      `json:"timeout"` // in milliseconds
	NotifyType  string   `json:"notifyType"`
	StatusKey   string   `json:"statusKey"` // of setStatus
	StatusText  string   `json:"statusText"`
}

type uiResponse struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	Value     *string `json:"value,omitempty"`
	Confirmed *bool   `json:"confirmed,omitempty"`
	Cancelled bool    `json:"cancelled,omitempty"`
}

// question is one that waits for its answer.
type question struct {
	id    string
	kind  chat.AskKind
	timer *time.Timer // nil if Pi waits forever
	// of a permission: what a yes for the whole Session covers, as it was when
	// asked
	reach reach
	call  permissionRequest // as far as it could be read
	// rule is the one a yes saves; nil if the question is of another kind
	rule *draft
	// options are those of nxy_ask; nil if the question is of another kind
	options []string
	about   string // the question of nxy_ask
	// of an AskStuck: the request of Pi that waits, and how many times it says
	request string
	times   int
	// searching is a permission to search the web: a yes for good is of the web
	searching bool
}

type answerRequest struct {
	id     string
	answer chat.Answer
	reply  chan error
}

// Answer replies to an open question, or cancels it.
func (s *Session) Answer(id string, a chat.Answer) error {
	req := answerRequest{id: id, answer: a, reply: make(chan error, 1)}
	select {
	case s.answers <- req:
	case <-s.quit:
		return ErrClosed
	case <-s.done:
		return ErrClosed
	}
	return <-req.reply // the loop answers every request it took
}

// extensionUI takes what an extension asks of the screen. What is neither a
// question, a notification nor a status reserved by nxy is ignored.
func (s *Session) extensionUI(line []byte) {
	var r uiRequest
	// a field of another shape leaves the rest of the request readable
	_ = json.Unmarshal(line, &r)
	switch kind := chat.AskKind(r.Method); {
	case r.Method == "notify" && s.limitNotified(r.Message):
	case r.Method == "notify":
		s.emit(chat.Event{Type: chat.Notice, Level: cmp.Or(r.NotifyType, "info"), Text: r.Message})
	case r.Method == "setStatus" && r.StatusKey == searchStatus:
		s.missingPrograms(r.StatusText)
	case r.Method == "setStatus" && r.StatusKey == providersStatus:
		s.listed = r.StatusText // goes with the response of the command
	case r.Method == "setStatus" && r.StatusKey == webStatus:
		s.webFailed(r.StatusText)
	case r.Method == "setStatus" && r.StatusKey == compactionStatus:
		s.summing(r.StatusText)
	case r.Method == "setStatus" && r.StatusKey == priceStatus:
		s.proc.tr.priced(r.StatusText)
	case r.Method == "setStatus" && r.StatusKey == spendStatus:
		s.spentLate(r.StatusText)
	case r.Method == "setStatus" && r.StatusKey == limitsStatus:
		s.limitsTold(r.StatusText)
	case kind == chat.AskInput && r.Title == reviewTitle:
		s.reviewAnswered(r)
	case kind == chat.AskInput && r.Title == permissionsTitle:
		s.permission(r)
	case kind == chat.AskInput && r.Title == trimTitle:
		s.shorten(r)
	case kind == chat.AskInput && r.Title == searchTitle:
		s.searched(r)
	case kind == chat.AskInput && r.Title == memoryTitle:
		s.toolOfNxy(r)
	case kind == chat.AskSelect, kind == chat.AskConfirm, kind == chat.AskInput, kind == chat.AskEditor:
		s.ask(kind, r)
	}
}

// toolOfNxy runs a tool of nxy: one of the work, nxy_output, nxy_locate or one
// of the memory.
func (s *Session) toolOfNxy(r uiRequest) {
	var p struct {
		Tool string `json:"tool"`
	}
	read := json.Unmarshal([]byte(r.Placeholder), &p) == nil
	if read && p.Tool == outputTool {
		s.output(r)
		return
	}
	if read && p.Tool == locateTool {
		s.locate(r)
		return
	}
	if read && workTool(p.Tool) {
		s.work(r)
		return
	}
	s.memorize(r)
}

func (s *Session) ask(kind chat.AskKind, r uiRequest) {
	q := &question{id: r.ID, kind: kind}
	if r.Timeout > 0 {
		q.timer = time.AfterFunc(time.Duration(r.Timeout)*time.Millisecond, func() {
			select {
			case s.lapsed <- q:
			case <-s.done:
			}
		})
	}
	s.open(q, chat.Ask{
		Kind: kind, Title: r.Title, Message: r.Message, Options: r.Options,
		Placeholder: r.Placeholder, Prefill: r.Prefill, TimeoutMS: r.Timeout,
	})
}

// open keeps a question until its answer and reports it.
func (s *Session) open(q *question, ask chat.Ask) {
	s.asked = append(s.asked, q)
	s.emit(chat.Event{Type: chat.Question, ID: q.id, Question: &ask})
	if s.stopping != nil { // an extension that waits would hold the stop back
		s.cancelAsked()
	}
}

func (s *Session) answer(req answerRequest) {
	i := slices.IndexFunc(s.asked, func(q *question) bool { return q.id == req.id })
	if i < 0 {
		req.reply <- ErrNoQuestion
		return
	}
	s.said.answered(s.asked[i], req.answer) // only here does the person answer
	s.reply(s.asked[i], req.answer)
	req.reply <- nil
}

// lapse cancels in the snapshot a question whose time is over. Pi is told
// nothing: it already went on by itself.
func (s *Session) lapse(q *question) {
	if slices.Contains(s.asked, q) {
		s.close(q, chat.Answer{Cancelled: true})
	}
}

// reply sends Pi the answer in the shape its kind of question expects.
func (s *Session) reply(q *question, a chat.Answer) {
	if q.rule != nil { // Pi waits for what was saved, not for the yes
		s.ruled(q, a)
		return
	}
	if q.options != nil { // of nxy_ask: a result of a tool, not a value
		s.picked(q, a)
		return
	}
	if q.kind == chat.AskStuck {
		s.unstuck(q, a)
		return
	}
	if q.searching {
		s.searchAnswered(q, a)
		return
	}
	r := uiResponse{Type: "extension_ui_response", ID: q.id}
	switch {
	case a.Cancelled:
		a = chat.Answer{Cancelled: true}
		r.Cancelled = true
	case q.kind == chat.AskConfirm:
		yes := a.Confirmed != nil && *a.Confirmed
		a = chat.Answer{Confirmed: &yes}
		r.Confirmed = &yes
	case q.kind == chat.AskPermission:
		yes := a.Confirmed != nil && *a.Confirmed
		reason := a.Value
		always := yes && a.Always && q.reach.covers != chat.CoversOnce
		if yes {
			reason = ""
		}
		if always {
			s.grants.add(q.reach)
		}
		a = chat.Answer{Confirmed: &yes, Always: always, Value: reason}
		v := denied(s.opts.Words, reason)
		if yes {
			v = s.letRun(q.call)
		}
		r.Value = encodeVerdict(v)
	default:
		a = chat.Answer{Value: a.Value}
		r.Value = &a.Value
	}
	s.respond(r)
	s.close(q, a)
}

// unstuck closes the question of a step that repeats: a yes goes on to its
// permission, and else it does not run and the model is told why.
func (s *Session) unstuck(q *question, a chat.Answer) {
	switch {
	case !a.Cancelled && a.Confirmed != nil && *a.Confirmed:
		yes := true
		s.stuck.forget(q.call)
		s.close(q, chat.Answer{Confirmed: &yes})
		s.consult(q.request, q.call, true)
	case !a.Cancelled && a.Value != "":
		s.stuck.forget(q.call)
		s.decide(q.request, verdict{Reason: s.opts.Words.Say("pi.stuck.told", "times", q.times, "answer", a.Value)})
		s.close(q, chat.Answer{Value: a.Value})
	default: // still counted: the next try is asked about too
		s.decide(q.request, verdict{Reason: s.opts.Words.Say("pi.stuck.cancelled", "times", q.times)})
		s.close(q, chat.Answer{Cancelled: true})
	}
}

// respond writes a response to the process, if there is one.
func (s *Session) respond(r uiResponse) {
	if s.proc != nil {
		line, _ := json.Marshal(r) // only strings and booleans: it cannot fail
		s.proc.in.push(append(line, '\n'))
	}
}

// close forgets a question and reports how it was answered.
func (s *Session) close(q *question, a chat.Answer) {
	if q.timer != nil {
		q.timer.Stop()
	}
	s.asked = slices.DeleteFunc(s.asked, func(other *question) bool { return other == q })
	s.emit(chat.Event{Type: chat.Answered, ID: q.id, Answer: &a})
}

// cancelAsked cancels every open question, telling Pi if it is still there.
func (s *Session) cancelAsked() {
	for len(s.asked) > 0 {
		s.reply(s.asked[0], chat.Answer{Cancelled: true})
	}
}
