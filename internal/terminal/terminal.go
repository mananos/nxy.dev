// Package terminal is the console: raw mode, the bytes that are typed, the size
// and the output, on Linux, macOS and Windows.
package terminal

import (
	"errors"
	"io"
	"os"
	"sync"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// ErrNotTerminal is returned by Open when input or output is not a terminal.
var ErrNotTerminal = words.NewFault("terminal.not_terminal")

// ErrNotHeld is returned by Lend once the terminal is closed or already lent.
var ErrNotHeld = words.NewFault("terminal.not_held")

// Terminal is a terminal in raw mode. Close it to leave it as it was, with a
// defer so that it also happens on an error or a panic.
type Terminal struct {
	in, out *os.File
	input   chan []byte
	shut    func() // closes input, once
	before  state
	control io.StringWriter // where the modes of the terminal are asked for: out
	window  window          // its title and its sound

	mu     sync.Mutex // guards lease, closed, full, shown and titled
	titled bool       // another title than the one of before is set
	lease  *reading   // nil while lent or closed
	closed bool
	full   bool // the full screen was asked for
	shown  bool // and is on now: not while lent or closed

	measure func() (cols, rows int, err error) // the size the console informs
	look    func() consoleWindow               // the window of the console
	tried   [2]int                             // the size of window the screen was last taken again for
	writing sync.Mutex                         // held by what writes on the screen

	closeErr error
}

// reading is one stretch of reading the terminal, between two lends.
type reading struct {
	reader *reader
	stop   chan struct{}
	done   chan struct{} // closed once the reader left
}

// The sequences that ask for pasted text to come between marks, and stop asking.
const (
	pasteOn  = "\x1b[?2004h"
	pasteOff = "\x1b[?2004l"
)

// The sequences of the full screen: the other screen (1049), the mouse with its
// buttons and drags (1002) told in the SGR format (1006), no cursor, and the
// keys with a modifier told apart, as Shift+Enter. They are undone in the
// reverse order: each screen keeps its own keys.
const (
	fullOn  = "\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?25l" + keysOn
	fullOff = keysOff + "\x1b[?25h\x1b[?1006l\x1b[?1002l\x1b[?1049l"
)

// Terminals have one of two ways to be asked for those keys, and ignore the
// other: modifyOtherKeys of xterm and the keyboard protocol of kitty.
const (
	keysOn  = "\x1b[>4;2m\x1b[>1u"
	keysOff = "\x1b[<u\x1b[>4m"
)

// Check reports, changing nothing, whether Open can work with in and out:
// ErrNotTerminal if they are not a terminal.
func Check(in, out *os.File) error {
	_, err := save(in, out)
	return err
}

// SizeOf is the size of the visible window of out, without raw mode.
func SizeOf(out *os.File) (cols, rows int, err error) { return size(out) }

// Colors lets the sequences of color be written to out, without raw mode, until
// done is called, which leaves it as it was. ok is false if out cannot take
// them: then they must not be written. done is never nil.
func Colors(out *os.File) (done func(), ok bool) { return allowColors(out) }

// Open puts the terminal made of in and out in raw mode and starts reading it.
// It changes nothing when it fails.
func Open(in, out *os.File) (*Terminal, error) {
	before, err := save(in, out)
	if err != nil {
		return nil, err
	}
	t := newTerminal(in, out, before)
	if err := t.take(); err != nil {
		return nil, err
	}
	return t, nil
}

// newTerminal is the terminal of in and out, not taken yet.
func newTerminal(in, out *os.File, before state) *Terminal {
	t := &Terminal{in: in, out: out, input: make(chan []byte), before: before, control: out}
	t.window = newWindow(t)
	t.measure = func() (int, int, error) { return size(t.out) }
	t.look = func() consoleWindow { return lookAtWindow(t.out) }
	t.shut = sync.OnceFunc(func() { close(t.input) })
	return t
}

// take puts the terminal in raw mode and starts reading it; on failure it leaves
// it as it was before Open.
func (t *Terminal) take() error {
	r, err := newReader(t.in)
	if err != nil {
		return err
	}
	if err := makeRaw(t.in, t.out, t.before); err != nil {
		r.close()
		return errors.Join(err, restore(t.in, t.out, t.before))
	}
	// so that pasting several lines does not press Enter at each one
	if _, err := t.control.WriteString(pasteOn); err != nil {
		r.close()
		return errors.Join(err, restore(t.in, t.out, t.before))
	}
	if t.full {
		if err := t.screen(true); err != nil {
			r.close()
			return errors.Join(err, t.screen(false), restore(t.in, t.out, t.before))
		}
	}
	t.lease = &reading{reader: r, stop: make(chan struct{}), done: make(chan struct{})}
	go t.read(t.lease)
	return nil
}

func (t *Terminal) read(l *reading) {
	defer close(l.done)
	for {
		b, err := l.reader.read(l.stop)
		if len(b) > 0 {
			select {
			case t.input <- b:
			case <-l.stop:
				return
			}
		}
		if err != nil {
			select {
			case <-l.stop: // told to leave
			default:
				t.shut() // the terminal is gone
			}
			return
		}
	}
}

// leave stops reading, if it is, and puts the terminal as it was before Open.
func (t *Terminal) leave() error {
	if l := t.lease; l != nil {
		close(l.stop)
		l.reader.wake()
		<-l.done
		l.reader.close()
		t.lease = nil
	}
	t.untitle()
	// these fail only if the terminal is gone
	if t.shown {
		_ = t.screen(false)
	}
	_, _ = t.control.WriteString(pasteOff)
	return restore(t.in, t.out, t.before)
}

// screen asks for the full screen or leaves it. Leaving a screen that is not on
// would move the cursor, so it is only done after asking for it.
func (t *Terminal) screen(on bool) error {
	sequences := fullOff
	if on {
		sequences = fullOn
	}
	t.shown = on
	_, err := t.control.WriteString(sequences)
	return err
}

// Full turns the full screen on or off: another screen, the mouse, no cursor and
// the keys with a modifier.
// It stays as asked across Lend, and Close leaves it. ErrNotHeld once the
// terminal is closed or while it is lent.
func (t *Terminal) Full(on bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lease == nil {
		return ErrNotHeld
	}
	t.full = on
	if on == t.shown {
		return nil
	}
	return t.screen(on)
}

// Input gives what is typed, as UTF-8 and terminal sequences; a chunk may cut
// either one. It is always the same channel, silent while the terminal is lent,
// and closes on Close or when the terminal is gone.
func (t *Terminal) Input() <-chan []byte { return t.input }

// Size is the size of the visible window. On the full screen it also takes it
// again if conhost left it smaller than its window: then it gives one row less
// this once, so that whoever draws sees a new size now and again at the next
// look, and draws it all.
func (t *Terminal) Size() (cols, rows int, err error) {
	cols, rows, err = t.measure()
	if err != nil || !t.mend(cols, rows) {
		return cols, rows, err
	}
	cols, rows, err = t.measure()
	return cols, max(rows-1, 1), err
}

// Write writes UTF-8 text and terminal sequences.
func (t *Terminal) Write(p []byte) (int, error) {
	t.writing.Lock()
	defer t.writing.Unlock()
	return t.out.Write(p)
}

// Lend leaves the terminal as it was before Open, stops reading it and calls run,
// which may give it to another program. Then it discards what was typed and not
// read, and takes the terminal back. An error means run was not called, or that
// the terminal could not be taken back: then Input is closed.
func (t *Terminal) Lend(run func()) error {
	t.mu.Lock()
	if t.lease == nil {
		t.mu.Unlock()
		return ErrNotHeld
	}
	err := t.leave()
	if err != nil {
		err = errors.Join(err, t.take())
		t.mu.Unlock()
		return err
	}
	t.mu.Unlock()

	run()

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed { // closed while lent: it stays as it was
		return nil
	}
	_ = drop(t.in) // if it fails, the leftovers reach Input
	if err := t.take(); err != nil {
		t.shut()
		return err
	}
	return nil
}

// Close stops reading and restores the terminal. Only the first call does it.
func (t *Terminal) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		t.closed = true
		t.closeErr = t.leave()
		t.shut()
	}
	return t.closeErr
}
