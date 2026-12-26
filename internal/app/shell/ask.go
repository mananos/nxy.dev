package shell

import (
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// askGuard is how long a question that has just shown up does not take keys,
// and how long after the last one it did not take: whoever was typing does not
// answer it without having seen it.
const askGuard = 500 * time.Millisecond

// asking is the question that takes the keys now. While there is one the box of
// messages takes none.
type asking struct {
	id       string
	q        chat.Ask
	since    time.Time // when it was seen, or a key was last ignored
	selected int       // from 1; 0 for a question that is answered writing
	typing   bool      // the option selected is answered writing
	box      input.Box // of what is written as the answer or the reason
}

// writing reports whether the question is answered typing, with no options.
func (a *asking) writing() bool {
	return a.q.Kind == chat.AskInput || a.q.Kind == chat.AskEditor
}

// takesText reports whether something is being written as the answer.
func (a *asking) takesText() bool { return a.writing() || a.typing }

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

// current makes a question the one that takes the keys, with the option of its
// kind marked.
func (s *shell) current(it chat.Item, since time.Time) {
	s.ask = &asking{id: it.ID, q: *it.Question, since: since, selected: render.Marked(s.Words, *it.Question)}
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
// reports false if there is no other. The one reached is guarded as a new one:
// an Enter that comes with the Tab does not answer what was not drawn.
func (s *shell) pass() bool {
	open := s.openQuestions()
	if len(open) < 2 {
		return false
	}
	s.keep()
	s.current(open[(s.place(open)+1)%len(open)], time.Now())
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

// answerKey gives a key to the open question, which takes all of them: none
// goes on to the box of messages. It reports false if there is no question.
func (s *shell) answerKey(k input.Key) bool {
	a := s.ask
	if a == nil {
		return false
	}
	if time.Since(a.since) < s.Guard {
		a.since = time.Now() // what was being typed goes nowhere
		return true
	}
	switch {
	case k.Kind == input.Tab && s.pass():
	case a.writing():
		s.writeKey(k)
	case a.typing:
		s.ownKey(k)
	case k.Kind == input.Up:
		a.selected = max(a.selected-1, 1)
	case k.Kind == input.Down:
		a.selected = min(a.selected+1, len(render.Choices(s.Words, a.q)))
	case k.Kind == input.Enter:
		s.choose()
	}
	return true
}

// option is the one selected, false for a question without options.
func (s *shell) option() (render.Choice, bool) {
	choices := render.Choices(s.Words, s.ask.q)
	if n := s.ask.selected; n > 0 && n <= len(choices) {
		return choices[n-1], true
	}
	return render.Choice{}, false
}

// choose answers with the option selected, or opens where it is written.
func (s *shell) choose() {
	c, ok := s.option()
	if !ok {
		return
	}
	yes := c.Role != render.RoleNo
	switch c.Role {
	case render.RoleValue:
		s.answer(chat.Answer{Value: c.Text})
	case render.RoleYes, render.RoleNo, render.RoleAlways:
		s.answer(chat.Answer{Confirmed: &yes, Always: c.Role == render.RoleAlways})
	case render.RoleWhy, render.RoleOwn:
		s.ask.typing = true
	}
}

// ownKey gives a key to the answer chosen to be written: the arrow up on its
// first row and erasing where nothing is written go back to the options.
func (s *shell) ownKey(k input.Key) {
	a := s.ask
	switch k.Kind {
	case input.Up:
		shown, at := a.box.Shown()
		if rows := input.Lay(shown, a.box.Width); len(rows) < 2 || at < rows[1].Start {
			a.typing = false
			return
		}
	case input.Backspace, input.WordBackspace, input.KillToStart:
		if a.box.Text() == "" {
			a.typing = false
			return
		}
	}
	s.writeKey(k)
}

// writeKey writes the answer. Unlike a message, it may be empty, save for one
// of the person's own to a list.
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
	if !a.typing {
		s.answer(chat.Answer{Value: text})
		return
	}
	switch c, _ := s.option(); c.Role {
	case render.RoleWhy:
		no := false
		s.answer(chat.Answer{Confirmed: &no, Value: strings.TrimSpace(text)})
	case render.RoleOwn:
		if strings.TrimSpace(text) == "" {
			return
		}
		// an extension never gets a value it did not offer: the list is cancelled,
		// and what was written goes to the model
		s.answer(chat.Answer{Cancelled: true})
		s.waiting = append(s.waiting, message{text: text})
		s.dispatch()
	}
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
		ID: a.id, Selected: a.selected, Writing: a.typing,
		Number: s.place(open) + 1, Total: len(open),
		Text: typed, Cursor: cursor,
	}
}
