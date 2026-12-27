package pi

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Compact has Pi sum up the conversation, taking care of what notes say, and
// returns once it did. The summary comes as a Compacted event. Pi would cut a
// turn to do it, so with something going on it refuses. A no comes back with its
// reason, and ErrStopped if Stop cut it.
func (s *Session) Compact(notes string) error {
	_, err := s.call(command{Type: "compact", CustomInstructions: notes})
	return err
}

// refuses says why Pi is not to be told to compact now, nil if it can be.
func (s *Session) refuses() error {
	switch {
	case s.running, s.compacting, s.stopping != nil, s.withdrawing != nil, len(s.pending) > 0, s.summingUp():
		return words.NewFault("pi.compact.busy")
	}
	return s.missing // nothing is sent to another model than the one asked for
}

// summingUp reports whether Pi was told to compact and did not answer.
func (s *Session) summingUp() bool {
	for _, c := range s.calls {
		if c.cmd.Type == "compact" {
			return true
		}
	}
	return false
}

// dropSummaries takes back the compactions that Pi was not told of yet.
func (s *Session) dropSummaries() {
	s.waiting = slices.DeleteFunc(s.waiting, func(req callRequest) bool {
		if req.cmd.Type != "compact" {
			return false
		}
		req.reply <- callResult{err: ErrStopped}
		return true
	})
}
