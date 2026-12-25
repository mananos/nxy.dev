package shell

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// summary is a compaction under way.
type summary struct{ stopped bool } // a stop was asked for

// compact has the engine sum up the conversation, taking care of what notes say.
// Messages wait until it ends.
func (s *shell) compact(notes string) {
	switch {
	case s.busy():
		s.say(s.Words.Say("shell.compact.busy"))
	case !slices.ContainsFunc(s.chat.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser }):
		s.say(s.Words.Say("shell.compact.empty"))
	default:
		s.summing = &summary{}
		engine := s.Chat
		s.aside(func() { s.summed <- engine.Compact(notes) })
	}
}

// summedUp takes what Compact returned.
func (s *shell) summedUp(err error) {
	stopped := s.summing.stopped
	s.summing = nil
	switch {
	case err == nil:
	case stopped:
		s.say(s.Words.Say("shell.compact.stopped"))
	default:
		// with no advice: there is no message to send again
		s.warn(s.Words.Error(err))
	}
}
