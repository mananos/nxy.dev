package shell

import (
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// A message sent while nothing runs is seen at once as the last of the
// conversation, until that of the engine comes, which may be after Send returns.

// expect shows m, which is about to be sent, if it is one to show at once.
func (s *shell) expect(m *message) {
	if s.coming == nil && !s.chat.Turn.Running {
		s.coming, s.givenUp = m, nil
	}
}

// expectNo takes away the message that was shown: it is not to be waited for.
func (s *shell) expectNo() { s.coming, s.givenUp = nil, nil }

// taken is told that the engine took m: from then on it is not waited for long.
// A command may leave nothing in the conversation, so it is not waited for.
func (s *shell) taken(m *message) {
	if s.coming != m {
		return
	}
	if _, ok := unsure(m.text); ok {
		s.expectNo()
		return
	}
	s.givenUp = time.After(quietAfter)
}

// land takes away the message that was shown once the engine has its own.
func (s *shell) land() {
	m := s.coming
	if m == nil {
		return
	}
	after := s.chat.Items[min(m.items, len(s.chat.Items)):]
	// the engine may not write it as it was given
	if s.arrived(m) || slices.ContainsFunc(after, func(it chat.Item) bool { return it.Kind == chat.KindUser }) {
		s.expectNo()
	}
}
