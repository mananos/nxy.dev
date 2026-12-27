package pi

import (
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// restarting is a restart under way: the process was asked to leave.
type restarting struct {
	reply chan error
	late  <-chan time.Time // when it is killed
}

// Restart closes an idle Pi and launches it again in the same conversation, with
// its model and permissions, so that it takes what was installed meanwhile.
// Nothing of a crash is told. With something going on it refuses. A new process
// that does not get ready shows up in Ready and in the next Send, as with Open.
func (s *Session) Restart() error {
	reply := make(chan error, 1)
	select {
	case s.restarts <- reply:
	case <-s.quit:
		return ErrClosed
	case <-s.done:
		return ErrClosed
	}
	return <-reply // the loop answers every request it took
}

func (s *Session) restart(reply chan error) {
	switch {
	case s.restarting != nil, s.running, s.compacting, s.stopping != nil, s.preparing,
		s.withdrawing != nil, len(s.pending) > 0, len(s.calls) > 0, len(s.asked) > 0:
		reply <- words.NewFault("pi.restart.busy")
	case s.proc == nil:
		reply <- s.launch()
	default:
		s.restarting = &restarting{reply: reply, late: time.After(closeGrace)}
		s.proc.in.close()
	}
}

// restarted launches again once the process that was asked to leave is gone.
// What arrived meanwhile is held for the new one.
func (s *Session) restarted(closing bool) {
	r := s.restarting
	s.restarting, s.proc = nil, nil
	err := error(ErrClosed)
	if !closing {
		err = s.launch()
	}
	if err != nil {
		s.abandon(err)
	}
	r.reply <- err
}
