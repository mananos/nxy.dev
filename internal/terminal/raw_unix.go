//go:build linux || darwin

package terminal

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// pollMillis is how often a quiet reader looks whether it has to leave.
const pollMillis = 50

// state is what raw mode changes.
type state struct{ termios unix.Termios }

func save(in, out *os.File) (state, error) {
	t, err := unix.IoctlGetTermios(int(in.Fd()), getTermios)
	if err != nil {
		return state{}, ErrNotTerminal
	}
	if _, err := unix.IoctlGetTermios(int(out.Fd()), getTermios); err != nil {
		return state{}, ErrNotTerminal
	}
	return state{*t}, nil
}

// Is reports whether f is a terminal.
func Is(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), getTermios)
	return err == nil
}

// makeRaw leaves output processing as it was: what is written is the same as
// outside raw mode.
func makeRaw(in, _ *os.File, before state) error {
	t := before.termios
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB
	t.Cflag |= unix.CS8
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	return unix.IoctlSetTermios(int(in.Fd()), setTermios, &t)
}

// allowColors has nothing to turn on here.
func allowColors(*os.File) (func(), bool) { return func() {}, true }

func restore(in, _ *os.File, before state) error {
	return unix.IoctlSetTermios(int(in.Fd()), setTermios, &before.termios)
}

func size(out *os.File) (int, int, error) {
	w, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, err
	}
	return int(w.Col), int(w.Row), nil
}

type reader struct {
	in  *os.File
	buf [4096]byte
}

func newReader(in *os.File) (*reader, error) { return &reader{in: in}, nil }

// read waits for input, or returns nothing once stop is closed.
func (r *reader) read(stop <-chan struct{}) ([]byte, error) {
	fd := int(r.in.Fd())
	for {
		select {
		case <-stop:
			return nil, io.EOF
		default:
		}
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, pollMillis)
		if errors.Is(err, unix.EINTR) || (err == nil && n == 0) {
			continue
		}
		if err != nil {
			return nil, err
		}
		n, err = unix.Read(fd, r.buf[:])
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.EOF
		}
		return append([]byte(nil), r.buf[:n]...), nil
	}
}

// wake does nothing: the reader looks at stop by itself.
func (r *reader) wake() {}

func (r *reader) close() {}

// lookAtWindow knows of no window: the size the terminal informs is the one.
func lookAtWindow(*os.File) consoleWindow { return consoleWindow{} }
