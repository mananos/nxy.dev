package shell

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// askGuard is how long a question that has just shown up does not take keys:
// whoever was typing does not answer it without having seen it.
const askGuard = 500 * time.Millisecond

// asking is the question that takes the keys now.
type asking struct {
	id       string
	q        chat.Ask
	since    time.Time
	selected int       // from 1; 0 for none
	typed    string    // the number typed to choose it
	message  bool      // a message is being written instead of an answer
	draft    string    // what the box of messages held before it
	no       int       // the place of the no of a permission; 0 for another question
	box      input.Box // of what is written as the answer or the reason
}

// wrote follows the box of messages while the question is open: once it changes
// there is a message being written, until it is sent or erased.
func (a *asking) wrote(before, now string) {
	if !a.message && now != before {
		a.message, a.draft = true, before
	}
	if a.message && (now == "" || now == a.draft) {
		a.message = false
	}
}

// writing reports whether the answer is typed rather than chosen.
func (a *asking) writing() bool {
	return a.q.Kind == chat.AskInput || a.q.Kind == chat.AskEditor
}

// why reports whether the no of a permission is chosen: what is typed then is its
// reason.
func (a *asking) why() bool { return a.no > 0 && a.selected == a.no }

// openQuestions are the questions that are open and not answered, in order.
func (s *shell) openQuestions() []chat.Item {
	var out []chat.Item
	for _, i := range s.questions.Of(s.chat) {
		if it := s.chat.Items[i]; it.Question != nil && !s.answered[it.ID] && !s.stopping {
			out = append(out, it)
		}
	}
	return out
}

// place is where the current question is among the open ones, or -1.
func (s *shell) place(open []chat.Item) int {
	return slices.IndexFunc(open, func(it chat.Item) bool { return s.ask != nil && it.ID == s.ask.id })
}

// nextQuestion keeps the current question while it is open, and else makes
// current the first that is, one at a time. One that lapsed or was cancelled
// leaves here.
func (s *shell) nextQuestion() {
	open := s.openQuestions()
	switch {
	case len(open) == 0:
		s.ask = nil
	case s.place(open) < 0:
		s.current(open[0], time.Now())
	}
}

// current makes a question the one that takes the keys, with nothing chosen.
func (s *shell) current(it chat.Item, since time.Time) {
	s.ask = &asking{id: it.ID, q: *it.Question, since: since}
	if it.Question.Kind == chat.AskPermission {
		s.ask.no = len(render.Choices(s.Words, *it.Question))
	}
	// whoever was writing in a list does not answer with it
	s.menu, s.pane = nil, nil
	s.closeFind()
	s.painter.Bottom() // and it is seen
	if box, ok := s.kept[it.ID]; ok {
		s.ask.box = box
	} else if it.Question.Prefill != "" {
		s.ask.box.Restore([]string{it.Question.Prefill})
	}
}

// keep holds what was written for a question that is left without an answer.
func (s *shell) keep() {
	if s.kept == nil {
		s.kept = map[string]input.Box{}
	}
	s.kept[s.ask.id] = s.ask.box
}

// pass goes to the next open question without answering the current one. It
// reports false if there is no other. Whoever asks for it sees it: it is not
// guarded.
func (s *shell) pass() bool {
	open := s.openQuestions()
	if len(open) < 2 {
		return false
	}
	a := s.ask
	s.keep()
	s.current(open[(s.place(open)+1)%len(open)], time.Time{})
	s.ask.message, s.ask.draft = a.message, a.draft
	return true
}

// reasked forgets what was done with a question that is asked again. Another one
// that is current stays as it is.
func (s *shell) reasked(id string) {
	delete(s.answered, id)
	delete(s.kept, id)
	if s.ask != nil && s.ask.id == id {
		s.ask = nil
	}
}

// answerKey gives a key to the open question. It reports false for a key that
// is for the message box.
func (s *shell) answerKey(k input.Key) bool {
	a := s.ask
	if a == nil {
		return false
	}
	if time.Since(a.since) < s.Guard {
		// what was being typed goes on in the box, and sends nothing
		return k.Kind == input.Enter || k.Kind == input.CtrlQ
	}
	if k.Kind == input.Tab && s.pass() {
		return true
	}
	if a.writing() {
		s.writeKey(k)
		return true
	}
	if a.message {
		return false
	}
	if a.why() {
		s.reasonKey(k)
		return true
	}
	n := len(render.Choices(s.Words, a.q))
	switch k.Kind {
	case input.Up:
		a.typed = ""
		if a.selected == 0 {
			a.selected = n
		} else {
			a.selected = max(a.selected-1, 1)
		}
	case input.Down:
		a.typed = ""
		a.selected = min(a.selected+1, n)
	case input.Rune:
		typed := a.typed + k.Text
		if i, err := strconv.Atoi(typed); err == nil && i >= 1 && i <= n && strconv.Itoa(i) == typed {
			a.selected, a.typed = i, typed
			break
		}
		s.compose()
		return false
	case input.Paste, input.NewLine:
		s.compose()
		return false
	case input.Backspace, input.WordBackspace, input.KillToStart:
		if a.typed == "" {
			break
		}
		if k.Kind == input.Backspace {
			a.typed = a.typed[:len(a.typed)-1]
		} else {
			a.typed = ""
		}
		a.selected, _ = strconv.Atoi(a.typed) // nothing left chooses nothing
	case input.Enter:
		s.choose()
	}
	return true
}

// compose turns what was typed to choose into the start of a message: nothing
// stays chosen, and the box gets all of it.
func (s *shell) compose() {
	a := s.ask
	a.message, a.draft = true, s.box.Text()
	if a.typed != "" {
		s.box.Handle(input.Key{Kind: input.Paste, Text: a.typed})
	}
	a.selected, a.typed = 0, ""
}

// choose sends the option selected, if there is one.
func (s *shell) choose() {
	a := s.ask
	choices := render.Choices(s.Words, a.q)
	if a.selected < 1 || a.selected > len(choices) {
		return
	}
	first := a.selected == 1
	switch a.q.Kind {
	case chat.AskSelect:
		s.answer(chat.Answer{Value: choices[a.selected-1]})
	case chat.AskConfirm:
		s.answer(chat.Answer{Confirmed: &first})
	case chat.AskPermission: // the no is answered with its reason, in reasonKey
		yes := true
		s.answer(chat.Answer{Confirmed: &yes, Always: !first})
	}
}

// reasonKey gives a key to the no of a permission: the arrows leave it, erasing
// where nothing is written unchooses it, and the rest writes the reason.
func (s *shell) reasonKey(k input.Key) {
	a := s.ask
	switch k.Kind {
	case input.Up:
		a.selected, a.typed = max(a.selected-1, 1), ""
	case input.Down: // it is the last one
	case input.Backspace, input.WordBackspace, input.KillToStart:
		if a.box.Text() == "" {
			a.selected, a.typed = 0, ""
			return
		}
		s.writeKey(k)
	default:
		s.writeKey(k)
	}
}

// writeKey writes the answer, or the reason of a no. Unlike a message, it may
// be empty.
func (s *shell) writeKey(k input.Key) {
	a := s.ask
	before := a.box.Text()
	text, ok := a.box.Handle(k)
	if !ok {
		if k.Kind != input.Enter || strings.TrimSpace(before) != "" {
			return
		}
		text = before
	}
	if a.why() {
		no := false
		s.answer(chat.Answer{Confirmed: &no, Value: strings.TrimSpace(text)})
		return
	}
	s.answer(chat.Answer{Value: text})
}

// answer gives the engine the answer, apart: it may take long. The next
// question, if any, is current at once.
func (s *shell) answer(reply chat.Answer) {
	id := s.ask.id
	if s.answered == nil {
		s.answered = map[string]bool{}
	}
	s.answered[id] = true
	delete(s.kept, id)
	s.unhint()
	engine := s.Chat
	s.aside(func() {
		if err := engine.Answer(id, reply); err != nil {
			select {
			case s.refused <- err:
			case <-s.gone:
			}
		}
	})
	s.nextQuestion()
}

// askView is what is drawn of the open question.
func (s *shell) askView() *render.AskView {
	a := s.ask
	if a == nil {
		return nil
	}
	typed, cursor := a.box.Shown()
	open := s.openQuestions()
	return &render.AskView{
		ID: a.id, Selected: a.selected, Message: a.message && !a.writing(),
		Number: s.place(open) + 1, Total: len(open),
		Text: typed, Cursor: cursor,
	}
}
