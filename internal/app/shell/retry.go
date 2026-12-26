package shell

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// retry sends again the last message of the person if the last turn failed, and
// only once: it does nothing while something of it is on its way.
func (s *shell) retry() {
	d, ok := s.again()
	if !ok || s.noRetry() {
		return
	}
	s.unhint()
	s.installs.newer = ""
	// the box is not touched: what is being written stays in it
	s.msgs.retry(d)
	s.dispatch()
}

// noRetry reports whether a failed turn is not to be tried again now.
func (s *shell) noRetry() bool {
	if s.msgs.noRetry() || s.feed.switching || s.summing.running || s.asks.current != nil {
		return true
	}
	_, failed := render.Retryable(s.chat)
	_, kept := s.again()
	return failed && !kept
}

// again is the message that trying again sends: the last one of the person, with
// its images. It reports false if there is none, or they are not in memory.
func (s *shell) again() (input.Draft, bool) {
	text, ok := render.Retryable(s.chat)
	if !ok {
		return input.Draft{}, false
	}
	for _, it := range slices.Backward(s.chat.Items) {
		if it.Kind == chat.KindUser && len(it.Images) > 0 {
			return s.msgs.recall(text, it.Images)
		}
		if it.Kind == chat.KindUser {
			break
		}
	}
	return input.Draft{Text: text}, true
}
