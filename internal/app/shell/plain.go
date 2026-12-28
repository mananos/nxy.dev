package shell

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// quietAfter is how long a message that was taken may go without starting a
// turn before it is given up.
const quietAfter = 5 * time.Second

// PlainConfig is what a conversation of one message, without a terminal and so
// with nobody to ask, runs with.
type PlainConfig struct {
	Chat  Chat
	Words *words.Words
	// Out takes the reply and nothing else; Errors, the warnings and failures.
	Out, Errors io.Writer
	Resumed     bool          // the conversation is a saved one: its notices were told
	Quiet       time.Duration // 0 for the usual time
}

// plainRun is the state of RunPlain.
type plainRun struct {
	PlainConfig
	told []string // the notices written
}

// RunPlain sends the message, follows the turn to its end and writes the last
// reply. Permissions are answered no and questions are cancelled. What it
// returns as an error is already written on Errors. It does not close the
// conversation.
func RunPlain(ctx context.Context, c PlainConfig, message string) error {
	p := &plainRun{PlainConfig: c}
	err := p.run(ctx, message)
	if err != nil {
		p.fail(err)
	}
	return err
}

func (p *plainRun) run(ctx context.Context, message string) error {
	if ctx.Err() != nil {
		return p.stop()
	}
	if err := p.command(message); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	said, last := p.Chat.Snapshot()
	before := len(said.Items)
	if !p.Resumed {
		for _, it := range said.Items {
			if it.Kind == chat.KindNotice {
				p.notice(it.Trouble, it.Text)
			}
		}
	}
	records := p.Chat.Follow(ctx, last)
	sent := make(chan error, 1)
	go func() { sent <- p.Chat.Send(message) }()

	started := false
	var quiet <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return p.stop()
		case err := <-sent:
			if err != nil {
				return err
			}
			if !started {
				quiet = time.After(cmp.Or(p.Quiet, quietAfter))
			}
		case <-quiet:
			if !started {
				return words.NewFault("shell.plain.no_reply")
			}
		case r, ok := <-records:
			if !ok {
				if ctx.Err() != nil {
					return p.stop()
				}
				return words.NewFault("shell.unsaved")
			}
			if r.Event == nil {
				continue
			}
			said.ApplyAt(*r.Event, r.At)
			started = started || r.Event.Type == chat.TurnStarted
			if done, err := p.take(*r.Event, said, before); done {
				return err
			}
		}
	}
}

// take acts on one event of the turn, and says if it was the last one.
func (p *plainRun) take(e chat.Event, said chat.Chat, before int) (bool, error) {
	switch e.Type {
	case chat.Question:
		p.refuse(e.ID, e.Question)
	case chat.Notice:
		p.notice(e.Trouble, e.Text)
	case chat.Retry:
		if e.Retry != nil {
			p.tell(render.Retrying(p.Words, *e.Retry))
		}
	case chat.TurnEnded:
		switch e.Result {
		case chat.Failed:
			return true, &chat.Problem{Trouble: e.Trouble, Err: errors.New(e.Text)}
		case chat.Stopped:
			return true, words.NewFault("shell.turn.stopped")
		}
		return true, p.reply(chat.Chat{Items: said.Items[min(before, len(said.Items)):]}.LastReply())
	}
	return false, nil
}

// command keeps from being sent what is a command of the shell, or one nobody
// knows.
func (p *plainRun) command(message string) error {
	name, _, ok := command(message)
	switch {
	case !ok:
		return nil
	case own[name].run != nil:
		if strings.Contains(message, "\n") { // as in the box, it is a message
			return nil
		}
		return words.NewFault("shell.plain.command", "command", name)
	}
	commands, err := p.Chat.Commands()
	if err != nil {
		return err
	}
	if !has(commands, name) {
		return words.NewFault("shell.unknown_command", "command", name)
	}
	return nil
}

// stop ends the turn that was cut from outside.
func (p *plainRun) stop() error {
	p.Chat.Stop()
	return words.NewFault("shell.turn.stopped")
}

// refuse answers a question: there is nobody to put it to.
func (p *plainRun) refuse(id string, q *chat.Ask) {
	if q == nil {
		return
	}
	a := chat.Answer{Cancelled: true}
	switch {
	case q.Kind == chat.AskStuck: // cancelled, the step does not run
		p.tell(p.Words.Say("shell.stuck.blocked", "what", q.Message, "why", render.StuckWords(p.Words, *q)))
	case q.Kind != chat.AskPermission:
		p.tell(p.Words.Say("shell.plain.unanswered", "question", strings.TrimSpace(q.Title+" "+q.Message)))
	case q.Review != nil: // Yolo is not offered to skip a review
		no := false
		a = chat.Answer{Confirmed: &no, Value: p.Words.Say("shell.plain.reason")}
		p.tell(p.unapproved(*q))
	case q.Search != nil: // nor does --no-ask say yes to a searcher
		no := false
		a = chat.Answer{Confirmed: &no, Value: p.Words.Say("shell.plain.reason")}
		said := p.Words.Say("shell.plain.blocked_search_unknown", "what", q.Message)
		if where := render.SearchWhere(*q.Search); where != "" {
			said = p.Words.Say("shell.plain.blocked_search", "what", q.Message, "where", where)
		}
		p.tell(said)
	case q.Secret != "": // --no-ask asks about these too
		no := false
		a = chat.Answer{Confirmed: &no, Value: p.Words.Say("shell.plain.reason")}
		p.tell(p.Words.Say("shell.plain.blocked_secret", "what", q.Message, "file", q.Secret))
	default:
		no := false
		a = chat.Answer{Confirmed: &no, Value: p.Words.Say("shell.plain.reason")}
		p.tell(p.blocked(*q))
	}
	// it fails only if the question is no longer open
	if err := p.Chat.Answer(id, a); err != nil {
		p.fail(err)
	}
}

// blocked says why a permission was not given, and names the mode that would let
// it run only if there is one.
func (p *plainRun) blocked(q chat.Ask) string {
	why := ""
	switch {
	case q.Harm != "":
		why = render.HarmWords(p.Words, q.Harm)
	case q.Risk != "":
		why = render.RiskWords(p.Words, q)
	}
	switch yolo := yoloRuns(q); {
	case why == "" && yolo:
		return p.Words.Say("shell.plain.blocked_yolo", "tool", q.Title, "what", q.Message)
	case why == "":
		return p.Words.Say("shell.plain.blocked", "tool", q.Title, "what", q.Message)
	case yolo:
		return p.Words.Say("shell.plain.blocked_risk", "what", q.Message, "why", why)
	}
	return p.Words.Say("shell.plain.blocked_harm", "what", q.Message, "why", why)
}

// unapproved says that a review did not let an action run, and why.
func (p *plainRun) unapproved(q chat.Ask) string {
	reason := render.ReviewReason(p.Words, *q.Review)
	if q.Review.Failed {
		return p.Words.Say("shell.plain.blocked_unreviewed", "tool", q.Title, "what", q.Message, "reason", reason)
	}
	return p.Words.Say("shell.plain.blocked_review", "tool", q.Title, "what", q.Message, "reason", reason)
}

// yoloRuns reports whether the Yolo mode runs without asking what is asked here,
// of one that is not a search and names no keys.
func yoloRuns(q chat.Ask) bool {
	if q.Covers == chat.CoversSite {
		return false // a page is asked about in Yolo too
	}
	switch q.Risk {
	case chat.RiskPublish, chat.RiskDownloaded, chat.RiskOutside:
		return false
	}
	switch q.Harm {
	case chat.HarmUnknown: // in Yolo it is not taken as harm
		return true
	case "":
		return q.Risk != "" || q.Covers != chat.CoversOnce
	}
	return false
}

func (p *plainRun) reply(text string) error {
	if text == "" {
		return words.NewFault("shell.plain.no_reply")
	}
	// tabs are of the reply: a script may need them
	_, err := fmt.Fprintln(p.Out, strings.TrimRight(render.CleanReply(text), "\n"))
	return err
}

func (p *plainRun) tell(text string) {
	fmt.Fprintf(p.Errors, "nxy shell: %s\n", render.Clean(text))
}

// plainTodos say what to do about a failure where there is no shell: no key and
// no command of it can be used.
var plainTodos = map[chat.Trouble]string{
	chat.TroubleLimit:   "shell.plain.todo.limit",
	chat.TroubleLogin:   "shell.plain.todo.login",
	chat.TroubleServer:  "shell.plain.todo.server",
	chat.TroubleCut:     "shell.plain.todo.cut",
	chat.TroubleTooLong: "shell.plain.todo.too_long",
	chat.TroubleCredits: "shell.plain.todo.credits",
}

// failure is a text of something that went wrong, with its kind if it has one.
func (p *plainRun) failure(t chat.Trouble, why string) string {
	if t == "" {
		return why
	}
	out := render.TroubleWords(p.Words, t) + ": " + why
	key, ok := plainTodos[t]
	if !ok {
		// one of no known kind that takes more than a line brings its own instructions
		if strings.Contains(strings.TrimSpace(why), "\n") {
			return out
		}
		key = "shell.plain.todo.other"
	}
	return out + "\n" + p.Words.Say(key)
}

func (p *plainRun) notice(t chat.Trouble, text string) {
	s := p.failure(t, text)
	p.told = append(p.told, s)
	p.tell(s)
}

// fail writes an error, unless a notice has said it.
func (p *plainRun) fail(err error) {
	var problem *chat.Problem
	trouble := chat.Trouble("")
	if errors.As(err, &problem) {
		trouble = problem.Trouble
	}
	if s := p.failure(trouble, p.Words.Error(err)); !slices.Contains(p.told, s) {
		p.tell(s)
	}
}
