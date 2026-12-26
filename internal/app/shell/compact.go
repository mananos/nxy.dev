package shell

import (
	"context"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// compaction is the summing up of the conversation.
type compaction struct {
	running bool // one asked here is under way
	stopped bool // a stop was asked for
	// since is when what sums up, asked here or not, was first seen
	since time.Time
}

// start is told that one was asked for.
func (c *compaction) start() { c.running, c.stopped = true, false }

// stop marks the one under way, if any.
func (c *compaction) stop() {
	if c.running {
		c.stopped = true
	}
}

// end is told that it ended, and reports whether a stop had been asked for.
func (c *compaction) end() (stopped bool) {
	c.running = false
	return c.stopped
}

// seen is since when the screen sees that the conversation is summed up, as of
// now; the zero time if it is not.
func (c *compaction) seen(compacting bool, now time.Time) time.Time {
	switch {
	case !compacting:
		c.since = time.Time{}
	case c.since.IsZero():
		c.since = now
	}
	return c.since
}

// compact has the engine sum up the conversation, taking care of what notes say.
// Messages wait until it ends.
func (s *shell) compact(notes string) {
	switch {
	case s.busy():
		s.say(s.Words.Say("shell.compact.busy"))
	case !slices.ContainsFunc(s.chat.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser }):
		s.say(s.Words.Say("shell.compact.empty"))
	default:
		s.summing.start()
		engine := s.Chat
		s.aside(func(_ context.Context, back comeBack) {
			err := engine.Compact(notes)
			back(drawn(func(s *shell) { s.summedUp(err) }))
		})
	}
}

// summedUp takes what Compact returned.
func (s *shell) summedUp(err error) {
	stopped := s.summing.end()
	switch {
	case err == nil:
	case stopped:
		s.say(s.Words.Say("shell.compact.stopped"))
	default:
		// with no advice: there is no message to send again
		s.warn(s.Words.Error(err))
	}
}
