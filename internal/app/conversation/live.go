package conversation

import (
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// flushAfter is how long the pieces of a block are joined before they are
// written.
const flushAfter = 100 * time.Millisecond

// Config is what a conversation is started or resumed with.
type Config struct {
	Store  Store
	Launch Launch
	Header session.Header // of the session; its Dir is where the engine works
	Model  string         // empty leaves the engine's, or the saved one
	Effort string         // thinking level; empty leaves the engine's, or the saved one
	// Brief makes the text the chat knows from the start; nil gives none.
	Brief func() string
	Now   func() time.Time // nil is time.Now
}

// brief is a new starting text, or none.
func (c Config) brief() string {
	if c.Brief == nil {
		return ""
	}
	return c.Brief()
}

// Live is a conversation that is going on and being saved. Its methods may be
// called from any goroutine.
type Live struct {
	engine  Engine
	log     Log
	done    chan struct{} // closed once every event of the engine was taken
	closing sync.Once
	closed  error // what Close returns

	// writing is held from saving a record until it is published, so that they
	// are published in the order of their numbers.
	writing sync.Mutex

	mu      sync.Mutex
	chat    chat.Chat        // of the saved records
	records []session.Record // saved, in order; only appended to
	summary session.Summary  // of records, for the title
	changed chan struct{}    // closed and replaced when there is news for a follower
	ended   bool             // no more records will come
	failed  error            // why it stopped being saved
}

// Start launches the engine and creates the session of the conversation. The
// caller must Close it.
func Start(c Config) (*Live, error) {
	brief := c.brief()
	engine, err := c.Launch(Options{Dir: c.Header.Dir, Model: c.Model, Effort: c.Effort, Brief: brief})
	if err != nil {
		return nil, err
	}
	// after launching: an engine that does not start leaves no empty session
	log, err := c.Store.Create(c.Header)
	if err != nil {
		return nil, errors.Join(err, engine.Close())
	}
	l := &Live{engine: engine, log: log, done: make(chan struct{}), changed: make(chan struct{})}
	l.briefed(brief)
	go l.record()
	return l, nil
}

// briefed saves the text the engine was launched with, before its events.
func (l *Live) briefed(text string) {
	if text != "" {
		l.save([]chat.Event{{Type: chat.Briefed, Text: text}})
	}
}

// record takes the events of the engine, which it never stops reading, and
// saves them.
func (l *Live) record() {
	defer close(l.done)
	var m session.Merger
	var flush <-chan time.Time // the deadline of what waits in m
	events := l.engine.Events()
	for {
		select {
		case e, ok := <-events:
			if !ok {
				l.save(m.Flush())
				return
			}
			l.save(m.Add(e))
			if flush == nil {
				flush = time.After(flushAfter)
			}
		case <-flush:
			flush = nil
			l.save(m.Flush())
		}
	}
}

// save writes events and then publishes them. After a failure nothing else is
// written: a conversation with a hole in it is not gone on with.
func (l *Live) save(events []chat.Event) {
	for _, e := range events {
		if l.err() != nil {
			return
		}
		if err := l.write(func() (session.Record, error) { return l.log.Append(e) }); err != nil {
			l.fail(err)
		}
	}
}

// write saves a record and publishes it, if it was written.
func (l *Live) write(save func() (session.Record, error)) error {
	l.writing.Lock()
	defer l.writing.Unlock()
	r, err := save()
	if r.N > 0 {
		l.publish(r)
	}
	return err
}

// Rename saves a title for the conversation and publishes it; an empty one
// removes it.
func (l *Live) Rename(title string) error {
	if err := l.err(); err != nil {
		return err
	}
	return l.write(func() (session.Record, error) { return l.log.Rename(title) })
}

func (l *Live) publish(r session.Record) {
	// as it is read back from disk, so that both give the same snapshot
	if line, err := r.Line(); err == nil {
		if saved, err := session.ReadRecord(line); err == nil {
			r = saved
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.Event != nil {
		l.chat.ApplyAt(*r.Event, r.At)
	}
	l.summary.Add(r)
	l.records = append(l.records, r)
	l.wake()
}

// wake tells the followers to look again. l.mu is held.
func (l *Live) wake() {
	close(l.changed)
	l.changed = make(chan struct{})
}

func (l *Live) fail(err error) {
	l.mu.Lock()
	l.failed = words.NewFault("conversation.unsaved").Because(err)
	l.ended = true // nothing else will be published: the followers are let go
	l.wake()
	l.mu.Unlock()
	go l.engine.Stop() // apart: its events keep being read meanwhile
}

func (l *Live) err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failed
}

// Send gives the engine a message, with its images. It fails once the
// conversation could not be saved.
func (l *Live) Send(text string, images ...chat.Image) error {
	return l.give(l.engine.Send, text, images)
}

// SendLater is Send for a message that waits for the running turn to end.
func (l *Live) SendLater(text string, images ...chat.Image) error {
	return l.give(l.engine.SendLater, text, images)
}

// give is a send, with the conversation saved before and after it.
func (l *Live) give(send func(string, ...chat.Image) error, text string, images []chat.Image) error {
	if err := l.err(); err != nil {
		return err
	}
	err := send(text, images...)
	if failed := l.err(); failed != nil {
		return failed
	}
	return err
}

// Withdraw takes a message out of the queue, without stopping anything; false if
// it was used already. It fails once the conversation could not be saved.
func (l *Live) Withdraw(text string, later bool) (bool, error) {
	if err := l.err(); err != nil {
		return false, err
	}
	taken, err := l.engine.Withdraw(text, later)
	if failed := l.err(); failed != nil {
		return false, failed
	}
	return taken, err
}

// Answer replies to an open question. It fails once the conversation could not
// be saved.
func (l *Live) Answer(id string, a chat.Answer) error {
	if err := l.err(); err != nil {
		return err
	}
	return l.engine.Answer(id, a)
}

// Stop ends the running turn and returns what was waiting in the queue.
func (l *Live) Stop() chat.Pending { return l.engine.Stop() }

// Models lists the models the engine has configured. It fails, like the four
// below, once the conversation could not be saved.
func (l *Live) Models() ([]chat.ModelInfo, error) {
	if err := l.err(); err != nil {
		return nil, err
	}
	return l.engine.Models()
}

// SetModel changes the model, also in the middle of a turn.
func (l *Live) SetModel(provider, id string) error {
	if err := l.err(); err != nil {
		return err
	}
	return l.engine.SetModel(provider, id)
}

// Efforts lists the thinking levels of the model in use.
func (l *Live) Efforts() ([]string, error) {
	if err := l.err(); err != nil {
		return nil, err
	}
	return l.engine.Efforts()
}

// SetEffort changes the thinking level.
func (l *Live) SetEffort(level string) error {
	if err := l.err(); err != nil {
		return err
	}
	return l.engine.SetEffort(level)
}

// SetMode changes how much is asked about, also in the middle of a turn.
func (l *Live) SetMode(m chat.Mode) error {
	if err := l.err(); err != nil {
		return err
	}
	return l.engine.SetMode(m)
}

// Commands names the commands the engine takes in a message.
func (l *Live) Commands() ([]chat.CommandInfo, error) {
	if err := l.err(); err != nil {
		return nil, err
	}
	return l.engine.Commands()
}

// Providers lists the providers that can be signed in to, reading again the one
// in refresh if there is one.
func (l *Live) Providers(refresh string) ([]chat.Provider, error) {
	if err := l.err(); err != nil {
		return nil, err
	}
	return l.engine.Providers(refresh)
}

// Restart launches an idle engine again in this conversation.
func (l *Live) Restart() error {
	if err := l.err(); err != nil {
		return err
	}
	return l.engine.Restart()
}

// Compact sums up the conversation.
func (l *Live) Compact(notes string) error {
	if err := l.err(); err != nil {
		return err
	}
	return l.engine.Compact(notes)
}

// Title is the one given by hand, or else the first message; empty if there is
// neither.
func (l *Live) Title() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.summary.Title()
}

// Snapshot is the conversation as saved, and the number of the last record in
// it, to Follow from.
func (l *Live) Snapshot() (chat.Chat, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.chat
	c.Items = slices.Clone(c.Items) // the only thing Apply changes in place
	n := 0
	if len(l.records) > 0 {
		n = l.records[len(l.records)-1].N
	}
	return c, n
}

// Close ends the engine, saves what waits and releases the session. Calling it
// again returns the same.
func (l *Live) Close() error {
	l.closing.Do(func() {
		err := l.engine.Close()
		<-l.done
		l.closed = errors.Join(l.err(), err, l.log.Close())
		l.mu.Lock()
		defer l.mu.Unlock()
		l.ended = true
		l.wake()
	})
	return l.closed
}
