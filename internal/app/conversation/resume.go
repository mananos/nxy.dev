package conversation

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Why a session that can be read cannot be gone on with, besides what the engine
// says when it is launched.
var (
	ErrOtherEngine = words.NewFault("conversation.other_engine")
	ErrNoResume    = words.NewFault("conversation.no_resume")
)

// briefKept is how long the saved starting text is repeated after the last use
// of the chat: the time the providers keep their cache.
const briefKept = time.Hour

// Resume goes on with the saved session that c.Header names by Dir and ID, with
// the engine of c.Header.Engine. The engine is launched with what it goes on by
// and with the saved model and effort, unless c gives others. A session without
// messages starts from nothing. Its starting text is the saved one if a turn of
// the chat ran within an hour, so that the cache of the provider holds;
// otherwise a new one is made, and saved if it says something else.
//
// What was left open is closed in the session before launching. A session that
// cannot be resumed is released and stays readable. The caller must Close what
// is returned.
func Resume(c Config) (*Live, error) {
	log, saved, err := c.Store.Open(c.Header.Dir, c.Header.ID)
	if err != nil {
		return nil, err
	}
	engine, made, err := relaunch(c, saved)
	if err != nil {
		return nil, errors.Join(err, log.Close())
	}
	l := &Live{
		engine: engine, log: log, done: make(chan struct{}), changed: make(chan struct{}),
		chat: saved.Chat, records: saved.Records,
	}
	for _, r := range saved.Records {
		l.summary.Add(r)
	}
	l.briefed(made)
	go l.record()
	return l, nil
}

// relaunch starts the engine that goes on with a saved session, and returns the
// starting text if it was made now.
func relaunch(c Config, saved session.Replayed) (Engine, string, error) {
	if saved.Header.Engine != c.Header.Engine {
		return nil, "", fmt.Errorf("%w (%s)", ErrOtherEngine, saved.Header.Engine)
	}
	o := Options{
		Dir:    c.Header.Dir,
		Model:  cmp.Or(c.Model, saved.Chat.Model),
		Effort: cmp.Or(c.Effort, saved.Chat.Effort),
	}
	for _, it := range saved.Chat.Items {
		if it.Kind == chat.KindNotice {
			o.Notices = append(o.Notices, it.Text)
		}
	}
	// Without a message the engine may have kept nothing to go on with.
	if slices.ContainsFunc(saved.Chat.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser }) {
		if saved.Chat.Session == "" {
			return nil, "", ErrNoResume
		}
		o.Session = saved.Chat.Session
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	var made string
	if saved.Chat.Brief != "" && now().Sub(lastUse(saved.Records)) < briefKept {
		o.Brief = saved.Chat.Brief
	} else {
		o.Brief = c.brief()
		if o.Brief != saved.Chat.Brief {
			made = o.Brief
		}
	}
	engine, err := c.Launch(o)
	return engine, made, err
}

// lastUse is when the last event of a turn was saved. What opening the chat
// writes does not count: nothing of it reaches the provider.
func lastUse(records []session.Record) time.Time {
	for _, r := range slices.Backward(records) {
		if r.Event != nil && ofTurn(*r.Event) {
			return r.At
		}
	}
	return time.Time{}
}

// ofTurn reports whether an event is of a call to the provider. Those of
// session.Closing are not: they only close what was cut.
func ofTurn(e chat.Event) bool {
	switch e.Type {
	case chat.TurnStarted, chat.User, chat.Text, chat.Thinking, chat.ToolStarted,
		chat.ToolOutput, chat.ToolEnded, chat.Usage, chat.Compacting:
		return true
	case chat.TurnEnded:
		return e.Trouble != chat.TroubleCut
	case chat.Compacted:
		return !e.Failed
	}
	return false
}
