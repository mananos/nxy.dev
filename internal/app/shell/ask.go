package shell

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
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

// questions are those put to the person: the one that takes the keys, those
// answered here, what was written for one left without an answer and which are
// open. It touches nothing else: what follows from them is done by who gives
// them the keys.
type questions struct {
	current  *asking // nil if none takes the keys
	answered map[string]bool
	kept     map[string]input.Box
	open     chat.OpenQuestions // of the conversation
}

// pressed is what came of a key given to the current question.
type pressed struct {
	answer *chat.Answer // the one chosen, if any
	own    string       // what was written instead of choosing, for the model
	passed bool         // another question is current now
	stop   bool         // the one chosen is to stop there, as with Esc
}

// id is that of the current question, empty without one.
func (q *questions) id() string {
	if q.current == nil {
		return ""
	}
	return q.current.id
}

// openIn are the questions of c that are open and not answered, in order; none
// while c is being stopped.
func (q *questions) openIn(c chat.Chat, stopping bool) []chat.Item {
	var out []chat.Item
	for _, i := range q.open.Of(c) {
		if it := c.Items[i]; it.Question != nil && !q.answered[it.ID] && !stopping {
			out = append(out, it)
		}
	}
	return out
}

// place is where the current question is among the open ones, or -1.
func (q *questions) place(open []chat.Item) int {
	return slices.IndexFunc(open, func(it chat.Item) bool { return q.current != nil && it.ID == q.current.id })
}

// next keeps the current question while it is open, and else makes current the
// first that is, one at a time. One that lapsed or was cancelled leaves here. It
// reports whether another one became current.
func (q *questions) next(w *words.Words, open []chat.Item, now time.Time) bool {
	switch {
	case len(open) == 0:
		q.current = nil
	case q.place(open) < 0:
		q.take(w, open[0], now)
		return true
	}
	return false
}

// take makes a question the one that takes the keys, with the option of its kind
// marked.
func (q *questions) take(w *words.Words, it chat.Item, since time.Time) {
	q.current = &asking{id: it.ID, q: *it.Question, since: since, selected: render.Marked(w, *it.Question)}
	if box, ok := q.kept[it.ID]; ok {
		q.current.box = box
	} else if it.Question.Prefill != "" {
		q.current.box.Restore(drafts([]string{it.Question.Prefill}))
	}
}

// keep holds what was written for a question that is left without an answer.
func (q *questions) keep() {
	if q.kept == nil {
		q.kept = map[string]input.Box{}
	}
	q.kept[q.current.id] = q.current.box
}

// pass goes to the next open question without answering the current one. It
// reports false if there is no other. The one reached is guarded as a new one:
// an Enter that comes with the Tab does not answer what was not drawn.
func (q *questions) pass(w *words.Words, open []chat.Item, now time.Time) bool {
	if len(open) < 2 {
		return false
	}
	q.keep()
	q.take(w, open[(q.place(open)+1)%len(open)], now)
	return true
}

// replied marks the current question as answered and gives its id. It stays
// current until next.
func (q *questions) replied() string {
	id := q.current.id
	if q.answered == nil {
		q.answered = map[string]bool{}
	}
	q.answered[id] = true
	delete(q.kept, id)
	return id
}

// reasked forgets what was done with a question that is asked again. Another one
// that is current stays as it is.
func (q *questions) reasked(id string) {
	delete(q.answered, id)
	delete(q.kept, id)
	if q.id() == id {
		q.current = nil
	}
}

// key gives a key to the current question, which there has to be; one that has
// just shown up does not take it for guard.
func (q *questions) key(w *words.Words, k input.Key, guard time.Duration, open []chat.Item) pressed {
	a := q.current
	switch {
	case time.Since(a.since) < guard:
		a.since = time.Now() // what was being typed goes nowhere
	case k.Kind == input.Tab && q.pass(w, open, time.Now()):
		return pressed{passed: true}
	case a.writing():
		return a.write(w, k)
	case a.typing:
		return a.ownKey(w, k)
	case k.Kind == input.Up:
		a.selected = max(a.selected-1, 1)
	case k.Kind == input.Down:
		a.selected = min(a.selected+1, len(render.Choices(w, a.q)))
	case k.Kind == input.Enter:
		return a.choose(w)
	}
	return pressed{}
}

// view is what is drawn of the current question, nil without one.
func (q *questions) view(open []chat.Item) *render.AskView {
	a := q.current
	if a == nil {
		return nil
	}
	typed, cursor := a.box.Shown()
	return &render.AskView{
		ID: a.id, Selected: a.selected, Writing: a.typing,
		Number: q.place(open) + 1, Total: len(open),
		Text: typed, Cursor: cursor,
	}
}

// option is the one selected, false for a question without options.
func (a *asking) option(w *words.Words) (render.Choice, bool) {
	choices := render.Choices(w, a.q)
	if n := a.selected; n > 0 && n <= len(choices) {
		return choices[n-1], true
	}
	return render.Choice{}, false
}

// choose answers with the option selected, or opens where it is written.
func (a *asking) choose(w *words.Words) pressed {
	c, ok := a.option(w)
	if !ok {
		return pressed{}
	}
	yes := c.Role != render.RoleNo
	switch c.Role {
	case render.RoleValue:
		return pressed{answer: &chat.Answer{Value: c.Text}}
	case render.RoleYes, render.RoleNo, render.RoleAlways:
		return pressed{answer: &chat.Answer{Confirmed: &yes, Always: c.Role == render.RoleAlways}}
	case render.RoleWhy, render.RoleOwn, render.RoleTry:
		a.typing = true
	case render.RoleGo:
		return pressed{answer: &chat.Answer{Confirmed: &yes}}
	case render.RoleLeave:
		return pressed{stop: true}
	}
	return pressed{}
}

// ownKey gives a key to the answer chosen to be written: the arrow up on its
// first row and erasing where nothing is written go back to the options.
func (a *asking) ownKey(w *words.Words, k input.Key) pressed {
	switch k.Kind {
	case input.Up:
		shown, at := a.box.Shown()
		if rows := input.Lay(shown, a.box.Width); len(rows) < 2 || at < rows[1].Start {
			a.typing = false
			return pressed{}
		}
	case input.Backspace, input.WordBackspace, input.KillToStart:
		if a.box.Text() == "" {
			a.typing = false
			return pressed{}
		}
	}
	return a.write(w, k)
}

// write writes the answer. Unlike a message, it may be empty, save for one of
// the person's own to a list and what to try.
func (a *asking) write(w *words.Words, k input.Key) pressed {
	before := a.box.Text()
	sent, ok := a.box.Handle(k)
	text := sent.Text
	if !ok {
		if k.Kind != input.Enter || strings.TrimSpace(before) != "" {
			return pressed{}
		}
		text = before
	}
	if !a.typing {
		return pressed{answer: &chat.Answer{Value: text}}
	}
	switch c, _ := a.option(w); c.Role {
	case render.RoleWhy:
		no := false
		return pressed{answer: &chat.Answer{Confirmed: &no, Value: strings.TrimSpace(text)}}
	case render.RoleTry:
		if said := strings.TrimSpace(text); said != "" {
			return pressed{answer: &chat.Answer{Value: said}}
		}
	case render.RoleOwn:
		switch {
		case strings.TrimSpace(text) == "":
		case a.q.Own:
			return pressed{answer: &chat.Answer{Value: text}}
		default:
			// an extension never gets a value it did not offer: the list is
			// cancelled, and what was written goes to the model
			return pressed{answer: &chat.Answer{Cancelled: true}, own: text}
		}
	}
	return pressed{}
}

// openQuestions are the questions that are open and not answered, in order.
func (s *shell) openQuestions() []chat.Item { return s.asks.openIn(s.chat, s.msgs.stopping) }

// nextQuestion makes current the question that takes the keys now, if any.
func (s *shell) nextQuestion() {
	if s.asks.next(s.Words, s.openQuestions(), time.Now()) {
		s.faceQuestion()
	}
}

// faceQuestion leaves in sight the question that became current.
func (s *shell) faceQuestion() {
	// whoever was writing in a list does not answer with it
	s.menu.open, s.pane = nil, nil
	s.closeFind()
	s.painter.Bottom() // and it is seen
}

// answerKey gives a key to the open question, which takes all of them: none
// goes on to the box of messages. It reports false if there is no question.
func (s *shell) answerKey(k input.Key) bool {
	if s.asks.current == nil {
		return false
	}
	got := s.asks.key(s.Words, k, s.Guard, s.openQuestions())
	switch {
	case got.passed:
		s.faceQuestion()
	case got.stop:
		s.stop()
		s.nextQuestion() // the stop cancels them: none takes keys now
	case got.answer != nil:
		s.answer(*got.answer)
		if got.own != "" {
			s.msgs.add(input.Draft{Text: got.own}, false)
			s.dispatch()
		}
	}
	return true
}

// answer gives the engine the answer, apart: it may take long. The next
// question, if any, is current at once.
func (s *shell) answer(reply chat.Answer) {
	id := s.asks.replied()
	s.unhint()
	engine := s.Chat
	s.aside(func(_ context.Context, back comeBack) {
		if err := engine.Answer(id, reply); err != nil {
			back(drawn(func(s *shell) { s.warn(s.failure(err)) }))
		}
	})
	s.nextQuestion()
}

// askView is what is drawn of the open question.
func (s *shell) askView() *render.AskView { return s.asks.view(s.openQuestions()) }
