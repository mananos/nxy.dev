package update

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The installed shell is a folder, ~/.nxy/shell, with a folder per version, the
// state and the lock of whoever changes them.
const (
	shellName = "shell"
	stateName = "state"
	lockName  = "lock"
)

// State says which version of the installed shell is used. It is written one
// key=value per line, so that the launcher scripts read it too.
type State struct {
	Channel  string // empty means stable
	Current  string
	Previous string
	others   []string // lines of another version of nxy, written back as they were
}

// ReadState reads the state of the shell in dir: the zero State when there is
// none. What is not understood is left out, so no value is a path.
func ReadState(dir string) (State, error) {
	b, err := os.ReadFile(filepath.Join(dir, stateName))
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, words.NewFault("update.save").Because(err)
	}
	var s State
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		switch {
		case !ok || key == "":
		case key == "channel":
			if value == Stable || value == Beta {
				s.Channel = value
			}
		case key == "current":
			if isVersion(value) {
				s.Current = value
			}
		case key == "previous":
			if isVersion(value) {
				s.Previous = value
			}
		default:
			s.others = append(s.others, line)
		}
	}
	return s, nil
}

// write replaces the state of dir at once.
func (s State) write(dir string) error {
	var b strings.Builder
	for _, kv := range [][2]string{{"channel=", s.Channel}, {"current=", s.Current}, {"previous=", s.Previous}} {
		if kv[1] != "" {
			b.WriteString(kv[0] + kv[1] + "\n")
		}
	}
	for _, line := range s.others {
		b.WriteString(line + "\n")
	}
	if err := platform.WriteAtomic(filepath.Join(dir, stateName), []byte(b.String())); err != nil {
		return words.NewFault("update.save").Because(err)
	}
	return nil
}

// with is the state once channel and v are chosen; an empty one stays as it
// was. The version that was in use becomes the previous one, unless it is no
// good: then the previous one stays.
func (s State) with(channel, v string, good func(string) bool) State {
	if channel != "" {
		s.Channel = channel
	}
	if v == "" || v == s.Current {
		return s
	}
	if good(s.Current) {
		s.Previous = s.Current
	} else if s.Previous == v {
		s.Previous = ""
	}
	s.Current = v
	return s
}

// Choose writes that v is the version in use of the shell in dir and channel
// its channel; an empty one stays as it was.
func Choose(dir, channel, v string) (State, error) {
	there := func(old string) bool { return installed(dir, old) }
	return change(dir, func(s State) (State, error) { return s.with(channel, v, there), nil })
}

// Back swaps the version in use and the previous one. It asks nothing of the
// network nor of the one in use.
func Back(dir string) (State, error) {
	return change(dir, func(s State) (State, error) {
		if !installed(dir, s.Previous) {
			return s, words.NewFault("update.back")
		}
		s.Current, s.Previous = s.Previous, s.Current
		return s, nil
	})
}

// change rewrites the state of dir, alone.
func change(dir string, edit func(State) (State, error)) (State, error) {
	unlock, err := lockShell(dir)
	if err != nil {
		return State{}, err
	}
	defer unlock()
	s, err := ReadState(dir)
	if err != nil {
		return State{}, err
	}
	next, err := edit(s)
	if err != nil {
		return s, err
	}
	if err := next.write(dir); err != nil {
		return s, err
	}
	return next, nil
}

// lockShell takes the lock of dir, which only one process holds, without
// waiting.
func lockShell(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, words.NewFault("update.save").Because(err)
	}
	lock, err := platform.TryLock(filepath.Join(dir, lockName))
	if errors.Is(err, platform.ErrLocked) {
		return nil, words.NewFault("update.busy")
	}
	if err != nil {
		return nil, words.NewFault("update.save").Because(err)
	}
	return func() { _ = lock.Unlock() }, nil
}

// At says whether exe is a program of an installed shell, and the folder of
// that shell.
func At(exe string) (string, bool) {
	verDir := filepath.Dir(exe)
	dir := filepath.Dir(verDir)
	if filepath.Base(dir) != shellName || !isVersion(filepath.Base(verDir)) || filepath.Base(exe) != exeName(runtime.GOOS) {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(dir, stateName)); err != nil {
		return "", false
	}
	return dir, true
}

func isVersion(v string) bool { return version.Compare(v, "0.0.0-beta.0") >= 0 }

// installed reports whether dir holds the program of v.
func installed(dir, v string) bool {
	if v == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, v, exeName(runtime.GOOS)))
	return err == nil && !st.IsDir()
}
