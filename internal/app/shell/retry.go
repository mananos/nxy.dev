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
	s.installs.newer = ""
	// the box is not touched: what is being written stays in it
	s.msgs.retry(text)
	s.dispatch()
}

// noRetry reports whether a failed turn is not to be tried again now.
func (s *shell) noRetry() bool {
	return s.msgs.noRetry() || s.feed.switching || s.summing.running || s.asks.current != nil
}
