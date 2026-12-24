package conversation

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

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

// Resume goes on with the saved session that c.Header names by Dir and ID, with
// the engine of c.Header.Engine. The engine is launched with what it goes on by
// and with the saved model and effort, unless c gives others. A session without
// messages starts from nothing.
//
// What was left open is closed in the session before launching. A session that
// cannot be resumed is released and stays readable. The caller must Close what
// is returned.
func Resume(c Config) (*Live, error) {
	log, saved, err := c.Store.Open(c.Header.Dir, c.Header.ID)
	if err != nil {
		return nil, err
	}
	engine, err := relaunch(c, saved)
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
	go l.record()
	return l, nil
}

// relaunch starts the engine that goes on with a saved session.
func relaunch(c Config, saved session.Replayed) (Engine, error) {
	if saved.Header.Engine != c.Header.Engine {
		return nil, fmt.Errorf("%w (%s)", ErrOtherEngine, saved.Header.Engine)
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
			return nil, ErrNoResume
		}
		o.Session = saved.Chat.Session
	}
	return c.Launch(o)
}
