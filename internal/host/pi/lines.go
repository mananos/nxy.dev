package pi

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/textdiff"
)

// countedSize is the biggest file, or content of a write, whose lines are
// counted.
const countedSize = 1 << 20

// count keeps the lines a write that is let run is going to add and remove: Pi
// says nothing of what there was. It has to be called before the tool runs.
func (s *Session) count(p permissionRequest) {
	if p.Tool != "write" {
		return
	}
	delete(s.written, p.ID) // Pi repeats the ids of calls
	raw, ok := fieldOf(p.Input, "path")
	after, given := fieldOf(p.Input, "content")
	if !ok || !given || !countable([]byte(after)) {
		return
	}
	path, err := piPath(s.folder(p.Dir), raw)
	if err != nil {
		return
	}
	before, ok := textOfFile(path)
	if !ok {
		return
	}
	n := countLines(before, after)
	if n == nil {
		return
	}
	if s.written == nil {
		s.written = map[string]*chat.Lines{}
	}
	s.written[p.ID] = n
}

// textOfFile is what a file holds, "" if it is not there. It reports false for
// one that is not counted: not a regular file, too big or binary.
func textOfFile(path string) (string, bool) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", true
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > countedSize {
		return "", false
	}
	b, err := os.ReadFile(path)
	if err != nil || !countable(b) {
		return "", false
	}
	return string(b), true
}

func countable(b []byte) bool {
	return len(b) <= countedSize && bytes.IndexByte(b, 0) < 0 && utf8.Valid(b)
}

// countLines is nil when the change is too big to be told apart: textdiff would
// then count every line as removed and added.
func countLines(before, after string) *chat.Lines {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a)*len(b) > textdiff.MaxLCSCells {
		return nil
	}
	n := &chat.Lines{}
	for _, op := range textdiff.DiffLines(before, after) {
		switch op.Op {
		case '+':
			n.Added++
		case '-':
			n.Removed++
		}
	}
	return n
}
