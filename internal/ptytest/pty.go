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
	mu   sync.Mutex
	raw  []byte
	seen int // end of the last text expected, in the clean output
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.raw = append(s.raw, p...)
	return len(p), nil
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
	all := clean(s.raw)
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
