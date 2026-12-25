// Package ptytest runs a program inside a simulated terminal, for tests: type
// keys, wait for a text and change the size. It works on Linux and Windows.
package ptytest

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/screentest"
)

// ErrUnsupported is returned by Start where there is no simulated terminal.
var ErrUnsupported = errors.New("ptytest: no simulated terminal on this system")

// sequences are the terminal ones: CSI, OSC, charset and single letter.
var sequences = regexp.MustCompile("\x1b\\[[0-9;:?<>=!]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b[()][A-Z0-9]|\x1b[=>78DME]")

// clean leaves the text alone: without sequences nor line breaks, which the
// terminal places as it pleases.
func clean(b []byte) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(sequences.ReplaceAllString(string(b), ""))
}

// screen keeps what the program wrote.
type screen struct {
	mu  sync.Mutex
	raw []byte
	// log is what Expect looks in: the output, but for the full screen, where only
	// the cells that change are written, the whole of each row written
	log  []byte
	seen int // end of the last text expected, in the clean log

	shown *screentest.Screen // what is seen of it
	half  []byte             // the start of a character cut in two writes
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.raw = append(s.raw, p...)
	s.show(p)
	return len(p), nil
}

// show draws p, keeping for later a character that is not whole yet. The lock
// is held.
func (s *screen) show(p []byte) {
	if s.shown == nil {
		s.log = append(s.log, p...)
		return
	}
	text := append(s.half, p...)
	end := len(text)
	for i := end - 1; i >= 0 && i >= end-utf8.UTFMax; i-- {
		if utf8.RuneStart(text[i]) {
			if !utf8.FullRune(text[i:]) {
				end = i
			}
			break
		}
	}
	s.shown.Touched()
	_, _ = s.shown.Write(text[:end])
	if s.shown.Alternate() {
		for _, y := range s.shown.Touched() {
			s.log = append(s.log, s.shown.Row(y)+"\n"...)
		}
	} else {
		s.log = append(s.log, text[:end]...)
	}
	s.half = append([]byte(nil), text[end:]...)
}

// size sets that of the screen seen.
func (s *screen) size(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		s.shown = screentest.New(cols, rows)
		s.shown.Console = true
		return
	}
	s.shown.Resize(cols, rows)
}

// Shown is what is seen on the terminal: what scrolled off and the screen, not
// all that was written to it.
func (s *screen) Shown() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return ""
	}
	return s.shown.History() + "\n" + s.shown.Text()
}

// Alternate reports whether the other screen is the one shown.
func (s *screen) Alternate() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown != nil && s.shown.Alternate()
}

// CursorHidden reports whether the cursor is not shown.
func (s *screen) CursorHidden() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown != nil && s.shown.CursorHidden()
}

// Output is everything the program wrote so far, without terminal sequences.
func (s *screen) Output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clean(s.raw)
}

// Raw is everything the program wrote so far, sequences included.
func (s *screen) Raw() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.raw)
}

func (s *screen) found(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := clean(s.log)
	from := min(s.seen, len(all))
	i := strings.Index(all[from:], text)
	if i < 0 {
		return false
	}
	s.seen = from + i + len(text)
	return true
}

// Expect waits until text shows up after the last one expected. A text with
// spaces may not match, as the terminal can move the cursor instead.
func (s *screen) Expect(text string, timeout time.Duration) error {
	for end := time.Now().Add(timeout); ; time.Sleep(10 * time.Millisecond) {
		if s.found(text) {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("ptytest: %q not seen in %v; output: %q", text, timeout, s.Output())
		}
	}
}
