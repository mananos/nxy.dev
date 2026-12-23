package sessions

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

// source is what a list does with a session file.
type source interface {
	io.ReaderAt
	io.Closer
	Stat() (os.FileInfo, error)
}

func openSource(path string) (source, error) { return os.Open(path) }

// cached is the summary saved next to a session: what its first Size bytes add
// up to. It is only a cache of the session file.
type cached struct {
	Size    int64           `json:"size"`
	Summary session.Summary `json:"summary"`
}

func summaryFile(base string) string { return base + ".summary.json" }

// List is the sessions of the folder dir, the last active first. One that
// cannot be read comes with its Err and the time of its file.
func (s *Store) List(dir string) ([]session.Entry, error) {
	project := s.project(dir)
	files, err := os.ReadDir(project)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []session.Entry
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".jsonl")
		if !ok || !session.ValidID(id) {
			continue
		}
		e := s.entry(filepath.Join(project, id))
		if errors.Is(e.Err, os.ErrNotExist) { // deleted meanwhile
			continue
		}
		e.Header.ID = id
		if e.Err != nil {
			if info, err := f.Info(); err == nil {
				e.Summary.Updated = info.ModTime().UTC()
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b session.Entry) int {
		return cmp.Or(b.Summary.Updated.Compare(a.Summary.Updated), cmp.Compare(a.Header.ID, b.Header.ID))
	})
	return out, nil
}

// entry reads a session for a list. A turn nobody is going on with failed; only
// then is the lock tried.
func (s *Store) entry(base string) session.Entry {
	h, sum, size, err := s.summary(base)
	if err == nil && sum.Running {
		lock, busy := takeLock(base)
		if !errors.Is(busy, ErrBusy) {
			// its writer may have finished between reading and locking
			h, sum, err = s.extend(base, h, sum, size)
			if busy == nil {
				_ = lock.Unlock()
			}
			if sum.Running {
				sum.Running, sum.Result = false, chat.Failed
			}
		}
	}
	return session.Entry{Header: h, Summary: sum, Err: err}
}

// summary adds up a session, reading its header and only what the saved summary
// does not cover, or all of it if there is no usable one. size is the bytes it
// covers.
func (s *Store) summary(base string) (h session.Header, sum session.Summary, size int64, err error) {
	f, err := s.openRead(base + ".jsonl")
	if err != nil {
		return h, sum, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return h, sum, 0, err
	}
	first, err := bufio.NewReader(io.NewSectionReader(f, 0, info.Size())).ReadBytes('\n')
	if errors.Is(err, io.EOF) {
		return h, sum, 0, errors.New("session: empty file or cut header")
	}
	if err != nil {
		return h, sum, 0, err
	}
	if h, err = session.ReadHeader(first); err != nil {
		return h, sum, 0, err
	}
	sum, size = session.NewSummary(h), int64(len(first))
	if c, ok := usable(base, f, size, info.Size()); ok {
		sum, size = c.Summary, c.Size
	}
	n, err := addTail(&sum, f, size, info.Size())
	return h, sum, size + n, err
}

// extend adds to a summary what was written after its first size bytes.
func (s *Store) extend(base string, h session.Header, sum session.Summary, size int64) (session.Header, session.Summary, error) {
	f, err := s.openRead(base + ".jsonl")
	if err != nil {
		return h, sum, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return h, sum, err
	}
	_, err = addTail(&sum, f, size, info.Size())
	return h, sum, err
}

// usable reads the saved summary of a session of total bytes. It has to cover
// the header, of header bytes, and end at the end of a line.
func usable(base string, f io.ReaderAt, header, total int64) (cached, bool) {
	var c cached
	data, err := os.ReadFile(summaryFile(base))
	if err != nil || json.Unmarshal(data, &c) != nil || c.Size < header || c.Size > total {
		return cached{}, false
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, c.Size-1); err != nil || last[0] != '\n' {
		return cached{}, false
	}
	return c, true
}

// addTail adds the whole lines between from and to, and returns their bytes.
func addTail(sum *session.Summary, f io.ReaderAt, from, to int64) (int64, error) {
	if to <= from {
		return 0, nil
	}
	data, err := io.ReadAll(io.NewSectionReader(f, from, to-from))
	if err != nil {
		return 0, err
	}
	return int64(addLines(sum, data)), nil
}

// addLines adds the records of the whole lines of data, skipping the ones that
// cannot be read, and returns the bytes of those lines.
func addLines(sum *session.Summary, data []byte) int {
	size := bytes.LastIndexByte(data, '\n') + 1
	for line := range bytes.Lines(data[:size]) {
		if r, err := session.ReadRecord(line); err == nil {
			sum.Add(r)
		}
	}
	return size
}

// saveSummary writes the summary next to the session. A failure is ignored: the
// list rebuilds from the session what is missing.
func saveSummary(base string, c cached) {
	if data, err := json.Marshal(c); err == nil {
		_ = platform.WriteAtomic(summaryFile(base), data)
	}
}
