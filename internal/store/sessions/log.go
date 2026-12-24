package sessions

import (
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// file is what a Log does with the session file.
type file interface {
	io.WriterAt
	io.Closer
	Truncate(size int64) error
	Sync() error
}

// Log is a session open for writing. It is safe for concurrent use.
type Log struct {
	mu     sync.Mutex
	f      file
	lock   *platform.FileLock
	size   int64 // bytes of the whole lines
	last   int   // number of the last record
	broken error // half a line could not be undone: nothing goes after it
	base   string
	sum    session.Summary // of the whole lines
}

// Append saves an event and returns the record it became. The end of a turn is
// synced to disk.
func (l *Log) Append(e chat.Event) (session.Record, error) {
	return l.write(session.Record{Event: &e}, e.Type == chat.TurnEnded)
}

// Rename saves a title given by hand; an empty one removes it.
func (l *Log) Rename(title string) (session.Record, error) {
	return l.write(session.Record{Title: &title}, false)
}

// write gives the record its number and time and appends it in one write. A
// record that was written is returned even if syncing it fails.
func (l *Log) write(r session.Record, sync bool) (session.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.f == nil:
		return session.Record{}, words.NewFault("sessions.closed").Because(os.ErrClosed)
	case l.broken != nil:
		return session.Record{}, l.broken
	}
	r.N, r.At = l.last+1, time.Now().UTC()
	line, err := r.Line()
	if err != nil {
		return session.Record{}, err
	}
	if _, err := l.f.WriteAt(line, l.size); err != nil {
		if undo := l.f.Truncate(l.size); undo != nil {
			l.broken = errors.Join(err, undo)
		}
		return session.Record{}, err
	}
	l.size += int64(len(line))
	l.last = r.N
	l.sum.Add(r)
	if !sync {
		return r, nil
	}
	err = l.f.Sync()
	l.save()
	return r, err
}

// save keeps the summary of what is written. l.mu is held.
func (l *Log) save() { saveSummary(l.base, cached{Size: l.size, Summary: l.sum}) }

// Close syncs, closes the file and releases the session. Calling it again does
// nothing.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Sync()
	l.save() // while the session is still locked
	err = errors.Join(err, l.f.Close(), l.lock.Unlock())
	l.f = nil
	return err
}
