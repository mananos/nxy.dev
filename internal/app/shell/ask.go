package shell

import (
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
	selected int    // from 1; 0 for none
	typed    string // the number typed to choose it
	message  bool   // a message is being written instead of an answer
	draft    string // what the box of messages held before it
	reason   bool
	box      input.Box // of what is written as the answer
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
	return a.reason || a.q.Kind == chat.AskInput || a.q.Kind == chat.AskEditor
}

// nextQuestion makes current the first question that is open and not answered,
// one at a time and in order. One that lapsed or was cancelled leaves here.
func (s *shell) nextQuestion() {
	for _, it := range s.chat.Items {
		if it.Kind != chat.KindQuestion || !it.Open || it.Question == nil || s.answered[it.ID] || s.stopping {
			continue
		}
		if s.ask == nil || s.ask.id != it.ID {
			s.ask = &asking{id: it.ID, q: *it.Question, since: time.Now()}
			// whoever was writing in a list does not answer with it
			s.menu, s.pane = nil, nil
			s.painter.Bottom() // and it is seen
			if it.Question.Prefill != "" {
				s.ask.box.Restore([]string{it.Question.Prefill})
			}
		}
		return
	}
	s.ask = nil
}

// reasked forgets what was done with a question that is asked again.
func (s *shell) reasked(id string) {
	delete(s.answered, id)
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
		return k.Kind == input.Enter
	}
	if a.writing() {
		s.writeKey(k)
		return true
	}
	if a.message {
		return false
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
	case chat.AskPermission: // the last is no; a yes for the chat may not be there
		if a.selected == len(choices) {
			a.reason = true
			return
		}
		yes := true
		s.answer(chat.Answer{Confirmed: &yes, Always: !first})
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
	if a.reason {
		no := false
		s.answer(chat.Answer{Confirmed: &no, Value: text})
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
	s.hint = ""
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
	return &render.AskView{
		ID: a.id, Selected: a.selected, Reason: a.reason, Message: a.message && !a.writing(),
		Text: a.box.Text(), Cursor: a.box.Cursor(),
	}
}
