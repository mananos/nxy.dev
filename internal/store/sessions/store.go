package sessions

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// ErrBusy: the session is open for writing somewhere else.
var ErrBusy = words.NewFault("sessions.busy")

const (
	dirMode  = 0o700
	fileMode = 0o600
	// lockWait is how long to insist on a lock: a reader takes it for a moment,
	// and Windows takes a while to release the one of a process that died.
	lockWait  = 200 * time.Millisecond
	lockPause = 10 * time.Millisecond
)

// Store keeps the sessions under one directory.
type Store struct {
	root     string
	openRead func(path string) (source, error) // to read for a list
	words    *words.Words                      // of what gets written into a session
}

// New is the store of the sessions under root. Nothing is created until a
// session is. said gives the text saved for a turn that was cut.
func New(root string, said *words.Words) *Store {
	return &Store{root: root, openRead: openSource, words: said}
}

// closing are the events that close what c left open.
func (s *Store) closing(c chat.Chat) []chat.Event {
	return session.Closing(c, s.words.Say("session.turn_cut"))
}

// project is the directory of the sessions of the folder dir.
func (s *Store) project(dir string) string {
	return filepath.Join(s.root, session.ProjectDir(platform.FolderKey(dir), runtime.GOOS == "windows"))
}

// path is the file of the session id of the folder dir, without extension.
func (s *Store) path(dir, id string) (string, error) {
	if !session.ValidID(id) {
		return "", words.NewFault("sessions.bad_id", "id", id)
	}
	return filepath.Join(s.project(dir), id), nil
}

// Create starts the session of h and returns it open for writing.
func (s *Store) Create(h session.Header) (*Log, error) {
	base, err := s.path(h.Dir, h.ID)
	if err != nil {
		return nil, err
	}
	h.Version = session.Version
	if h.Created.IsZero() {
		h.Created = time.Now().UTC()
	}
	line, err := h.Line()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(base), dirMode); err != nil {
		return nil, err
	}
	lock, err := takeLock(base)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(base+".jsonl", os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if err != nil {
		return nil, errors.Join(err, lock.Unlock())
	}
	if _, err := f.Write(line); err != nil {
		return nil, errors.Join(err, f.Close(), os.Remove(base+".jsonl"), lock.Unlock())
	}
	return &Log{f: f, lock: lock, size: int64(len(line)), base: base, sum: session.NewSummary(h)}, nil
}

// Open takes a session to go on writing it, or ErrBusy if somebody else has it.
// What was left open by whoever wrote it before is closed, on disk too, and a
// cut last line is removed.
func (s *Store) Open(dir, id string) (*Log, session.Replayed, error) {
	base, lock, err := s.take(dir, id)
	if err != nil {
		return nil, session.Replayed{}, err
	}
	l, r, err := open(base, lock)
	if err != nil {
		return nil, session.Replayed{}, errors.Join(err, lock.Unlock())
	}
	for _, e := range s.closing(r.Chat) {
		rec, err := l.Append(e)
		if err != nil {
			return nil, session.Replayed{}, errors.Join(err, l.Close())
		}
		r.Chat.Apply(e)
		r.Last, r.Records = rec.N, append(r.Records, rec)
	}
	r.Size = int(l.size)
	return l, r, nil
}

// open reads the file of a session whose lock is held and leaves it ready to
// append to.
func open(base string, lock *platform.FileLock) (*Log, session.Replayed, error) {
	f, err := os.OpenFile(base+".jsonl", os.O_RDWR, fileMode)
	if err != nil {
		return nil, session.Replayed{}, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, session.Replayed{}, errors.Join(err, f.Close())
	}
	r, err := session.Replay(data)
	if err == nil && r.Size < len(data) {
		err = f.Truncate(int64(r.Size))
	}
	if err != nil {
		return nil, session.Replayed{}, errors.Join(err, f.Close())
	}
	sum := session.NewSummary(r.Header)
	addLines(&sum, data[bytes.IndexByte(data, '\n')+1:r.Size])
	return &Log{f: f, lock: lock, size: int64(r.Size), last: r.Last, base: base, sum: sum}, r, nil
}

// Rename gives the session a title by hand, or removes it with an empty one. It
// fails with ErrBusy if somebody else is writing the session.
func (s *Store) Rename(dir, id, title string) error {
	base, lock, err := s.take(dir, id)
	if err != nil {
		return err
	}
	l, _, err := open(base, lock)
	if err != nil {
		return errors.Join(err, lock.Unlock())
	}
	_, err = l.Rename(title)
	return errors.Join(err, l.Close())
}

// Delete removes what nxy keeps of a session: nothing of the engine. It fails
// with ErrBusy if somebody is writing the session.
func (s *Store) Delete(dir, id string) error {
	base, lock, err := s.take(dir, id)
	if err != nil {
		return err
	}
	return erase(base, lock)
}

// DeleteWithEngine is Delete of a session and of what its engine keeps of it.
// With the lock held, remove is given the files of the engine noted in it, and
// only if it goes well is what nxy keeps removed.
func (s *Store) DeleteWithEngine(dir, id string, remove func(files []string) error) error {
	base, lock, err := s.take(dir, id)
	if err != nil {
		return err
	}
	files, err := engineFiles(base + ".jsonl")
	if err == nil {
		err = remove(files)
	}
	if err != nil {
		return errors.Join(err, lock.Unlock())
	}
	return erase(base, lock)
}

// engineFiles are the files of the engine noted in the session file at path,
// each one once. A line that cannot be read says none, so that a damaged session
// can be deleted too.
func engineFiles(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range bytes.Split(data, []byte("\n")) {
		r, err := session.ReadRecord(line)
		if err != nil || r.Event == nil || r.Event.Type != chat.Session {
			continue
		}
		if file := r.Event.Session; file != "" && !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	return files, nil
}

// erase removes the files of the session at base, whose lock is held, and frees
// it.
func erase(base string, lock *platform.FileLock) error {
	err := os.Remove(summaryFile(base))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err == nil {
		err = os.Remove(base + ".jsonl")
	}
	if err = errors.Join(err, lock.Unlock()); err != nil {
		return err
	}
	// Windows does not remove an open file, so this goes after unlocking. Without
	// its session a lock file that stays is harmless.
	_ = os.Remove(base + ".lock")
	return nil
}

// take locks a session that exists.
func (s *Store) take(dir, id string) (string, *platform.FileLock, error) {
	base, err := s.path(dir, id)
	if err != nil {
		return "", nil, err
	}
	// before locking: there is no lock file for what does not exist
	if _, err := os.Stat(base + ".jsonl"); err != nil {
		return "", nil, err
	}
	lock, err := takeLock(base)
	return base, lock, err
}

// Read is what a session holds, whoever has it open. A turn still open is going
// on if somebody is writing it, and else it is closed as failed, without
// writing anything.
func (s *Store) Read(dir, id string) (session.Replayed, error) {
	base, err := s.path(dir, id)
	if err != nil {
		return session.Replayed{}, err
	}
	r, err := replay(base + ".jsonl")
	if err != nil || len(s.closing(r.Chat)) == 0 {
		return r, err
	}
	lock, err := takeLock(base)
	if errors.Is(err, ErrBusy) {
		return r, nil
	}
	if err == nil {
		defer lock.Unlock()
		// its writer may have finished between reading and locking
		if r, err = replay(base + ".jsonl"); err != nil {
			return r, err
		}
	}
	// a lock that cannot even be tried (read-only disk) means nobody writes
	for _, e := range s.closing(r.Chat) {
		r.Chat.Apply(e)
	}
	return r, nil
}

func replay(path string) (session.Replayed, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return session.Replayed{}, err
	}
	return session.Replay(data)
}

// takeLock takes the lock of a session, a file apart so that on Windows, where
// a lock is mandatory, the session can still be read.
func takeLock(base string) (*platform.FileLock, error) {
	deadline := time.Now().Add(lockWait)
	for {
		lock, err := platform.TryLock(base + ".lock")
		if !errors.Is(err, platform.ErrLocked) {
			return lock, err
		}
		if time.Now().After(deadline) {
			return nil, ErrBusy
		}
		time.Sleep(lockPause)
	}
}
