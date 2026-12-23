// Package terminal is the console: raw mode, the bytes that are typed, the size
// and the output, on Linux, macOS and Windows.
package terminal

import (
	"errors"
	"os"
	"sync"
)

// ErrNotTerminal is returned by Open when input or output is not a terminal.
var ErrNotTerminal = errors.New("not a terminal: input and output must both be one (no pipes nor redirections)")

// Terminal is a terminal in raw mode. Close it to leave it as it was, with a
// defer so that it also happens on an error or a panic.
type Terminal struct {
	out    *os.File
	input  chan []byte
	stop   chan struct{}
	done   chan struct{} // closed once the reader left
	reader *reader
	before state

	once     sync.Once
	closeErr error
}

// The sequences that ask for pasted text to come between marks, and stop asking.
const (
	pasteOn  = "\x1b[?2004h"
	pasteOff = "\x1b[?2004l"
)

// Check reports, changing nothing, whether Open can work with in and out:
// ErrNotTerminal if they are not a terminal.
func Check(in, out *os.File) error {
	_, err := save(in, out)
	return err
}

// Open puts the terminal made of in and out in raw mode and starts reading it.
// It changes nothing when it fails.
func Open(in, out *os.File) (*Terminal, error) {
	before, err := save(in, out)
	if err != nil {
		return nil, err
	}
	stop := make(chan struct{})
	r, err := newReader(in)
	if err != nil {
		return nil, err
	}
	if err := makeRaw(in, out, before); err != nil {
		r.close()
		return nil, errors.Join(err, restore(in, out, before))
	}
	// so that pasting several lines does not press Enter at each one
	if _, err := out.WriteString(pasteOn); err != nil {
		r.close()
		return nil, errors.Join(err, restore(in, out, before))
	}
	t := &Terminal{out: out, input: make(chan []byte), stop: stop, done: make(chan struct{}), reader: r, before: before}
	go t.read()
	return t, nil
}

func (t *Terminal) read() {
	defer close(t.done)
	defer close(t.input)
	for {
		b, err := t.reader.read(t.stop)
		if len(b) > 0 {
			select {
			case t.input <- b:
			case <-t.stop:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// Input gives what is typed, as UTF-8 and terminal sequences; a chunk may cut
// either one. It closes on Close or when the terminal is gone.
func (t *Terminal) Input() <-chan []byte { return t.input }

// Size is the size of the visible window.
func (t *Terminal) Size() (cols, rows int, err error) { return size(t.out) }

// Write writes UTF-8 text and terminal sequences.
func (t *Terminal) Write(p []byte) (int, error) { return t.out.Write(p) }

// Close stops reading and restores the terminal. Only the first call does it.
func (t *Terminal) Close() error {
	t.once.Do(func() {
		close(t.stop)
		t.reader.wake()
		<-t.done
		_, _ = t.out.WriteString(pasteOff) // fails only if the terminal is gone
		t.closeErr = restore(t.reader.in, t.out, t.before)
		t.reader.close()
	})
	return t.closeErr
}
