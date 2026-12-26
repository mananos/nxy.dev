package shell

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// signingIn is what is left pending until someone signs in to a provider.
type signingIn struct {
	noProvider bool // there is no provider ready, until a login
	sessions   bool // the list of sessions opens after that login
	unusable   bool // the model of the conversation cannot be used
}

// offer notes that there is no provider ready. With sessions, their list follows
// the login.
func (p *signingIn) offer(sessions bool) { p.noProvider, p.sessions = true, sessions }

// done notes that there is a provider, and reports whether the list of sessions
// was to follow.
func (p *signingIn) done() (sessions bool) {
	sessions = p.sessions
	p.noProvider, p.sessions = false, false
	return sessions
}

// usable reports whether current, the model of the conversation, is one of models
// and can be used.
func (p *signingIn) usable(current string, models []chat.ModelInfo) bool {
	return !p.unusable && slices.ContainsFunc(models, func(m chat.ModelInfo) bool {
		return m.Provider+"/"+m.ID == current
	})
}
