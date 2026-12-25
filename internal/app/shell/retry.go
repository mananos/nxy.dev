package shell

import "github.com/mananos/nxy.dev/v2/internal/shell/render"

// retry sends again the last message of the person if the last turn failed, and
// only once: it does nothing while something of it is on its way.
func (s *shell) retry() {
	text, ok := render.Retryable(s.chat)
	if !ok || s.noRetry() {
		return
	}
	s.unhint()
	s.newer, s.retried = "", true
	// the box is not touched: what is being written stays in it
	s.waiting = append(s.waiting, message{text: text})
	s.dispatch()
}

// noRetry reports whether a failed turn is not to be tried again now.
func (s *shell) noRetry() bool {
	return s.retried || s.stopping || s.switching || s.sending != nil || len(s.waiting) > 0 ||
		s.coming != nil || s.summing != nil || s.ask != nil
}
