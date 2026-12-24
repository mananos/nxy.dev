package terminal

import (
	"errors"
	"io"
	"os"
	"regexp"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

const utf8CodePage = 65001

// x/sys does not wrap these two.
var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	readConsoleInput  = kernel32.NewProc("ReadConsoleInputW")
	numberInputEvents = kernel32.NewProc("GetNumberOfConsoleInputEvents")
)

// inputRecord is INPUT_RECORD read as a KEY_EVENT_RECORD, its largest member.
type inputRecord struct {
	eventType uint16
	_         uint16
	keyDown   int32
	repeat    uint16
	key       uint16
	scan      uint16
	char      uint16
	control   uint32
}

const (
	keyEvent = 1
	vkMenu   = 0x12 // Alt
)

// state is what raw mode changes.
type state struct {
	in, out     uint32 // console modes
	inCP, outCP uint32
}

func save(in, out *os.File) (state, error) {
	var s state
	if windows.GetConsoleMode(windows.Handle(in.Fd()), &s.in) != nil ||
		windows.GetConsoleMode(windows.Handle(out.Fd()), &s.out) != nil {
		return state{}, ErrNotTerminal
	}
	var err error
	if s.inCP, err = windows.GetConsoleCP(); err != nil {
		return state{}, err
	}
	if s.outCP, err = windows.GetConsoleOutputCP(); err != nil {
		return state{}, err
	}
	return s, nil
}

// ptyPipe is the name of the pipe that stands for a terminal of Git Bash, or of
// Cygwin, without ConPTY.
var ptyPipe = regexp.MustCompile(`^\\(msys|cygwin)-[0-9a-f]+-pty[0-9]+-(from|to)-master$`)

// Is reports whether a person is at the other end of f: a console, or the
// terminal of Git Bash that Open cannot work with.
func Is(f *os.File) bool {
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		return true
	}
	if t, err := windows.GetFileType(h); err != nil || t != windows.FILE_TYPE_PIPE {
		return false
	}
	// FILE_NAME_INFO: the length in bytes and then the name
	var info struct {
		length uint32
		name   [windows.MAX_PATH]uint16
	}
	if windows.GetFileInformationByHandleEx(h, windows.FileNameInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))) != nil {
		return false
	}
	n := min(int(info.length/2), len(info.name))
	return ptyPipe.MatchString(windows.UTF16ToString(info.name[:n]))
}

// makeRaw asks for keys as VT sequences and for VT output, both in UTF-8. A
// "\n" written keeps returning the carriage.
func makeRaw(in, out *os.File, before state) error {
	inMode := before.in &^ (windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT |
		windows.ENABLE_PROCESSED_INPUT | windows.ENABLE_MOUSE_INPUT | windows.ENABLE_WINDOW_INPUT)
	inMode |= windows.ENABLE_VIRTUAL_TERMINAL_INPUT
	outMode := before.out &^ windows.DISABLE_NEWLINE_AUTO_RETURN
	outMode |= windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if err := windows.SetConsoleMode(windows.Handle(in.Fd()), inMode); err != nil {
		return err
	}
	if err := windows.SetConsoleMode(windows.Handle(out.Fd()), outMode); err != nil {
		return err
	}
	if err := windows.SetConsoleCP(utf8CodePage); err != nil {
		return err
	}
	return windows.SetConsoleOutputCP(utf8CodePage)
}

// restore puts back everything it can, even if one part fails.
func restore(in, out *os.File, before state) error {
	return errors.Join(
		windows.SetConsoleMode(windows.Handle(in.Fd()), before.in),
		windows.SetConsoleMode(windows.Handle(out.Fd()), before.out),
		windows.SetConsoleCP(before.inCP),
		windows.SetConsoleOutputCP(before.outCP),
	)
}

// drop discards what was typed and not read yet.
func drop(in *os.File) error {
	return windows.FlushConsoleInputBuffer(windows.Handle(in.Fd()))
}

func size(out *os.File) (int, int, error) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(out.Fd()), &info); err != nil {
		return 0, 0, err
	}
	w := info.Window
	return int(w.Right-w.Left) + 1, int(w.Bottom-w.Top) + 1, nil
}

// reader takes the key events of the console. Reading it as a file or with
// ReadConsole would block on events that carry no text, with no way to cancel,
// and as a file it also loses what is not ASCII.
type reader struct {
	in      *os.File
	stopped windows.Handle // event set by wake
	high    rune           // first half of a surrogate pair still alone
}

func newReader(in *os.File) (*reader, error) {
	stopped, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	return &reader{in: in, stopped: stopped}, nil
}

// read waits for input, or returns nothing once woken.
func (r *reader) read(<-chan struct{}) ([]byte, error) {
	h := windows.Handle(r.in.Fd())
	for {
		got, err := windows.WaitForMultipleObjects([]windows.Handle{r.stopped, h}, false, windows.INFINITE)
		if err != nil {
			return nil, err
		}
		if got == windows.WAIT_OBJECT_0 {
			return nil, io.EOF
		}
		var pending uint32
		if ok, _, err := numberInputEvents.Call(uintptr(h), uintptr(unsafe.Pointer(&pending))); ok == 0 {
			return nil, err
		}
		if pending == 0 {
			continue
		}
		var records [256]inputRecord
		var n uint32
		if ok, _, err := readConsoleInput.Call(uintptr(h), uintptr(unsafe.Pointer(&records[0])),
			uintptr(len(records)), uintptr(unsafe.Pointer(&n))); ok == 0 {
			return nil, err
		}
		if b := r.text(records[:n]); len(b) > 0 {
			return b, nil
		}
	}
}

func (r *reader) text(records []inputRecord) []byte {
	var out []byte
	for _, rec := range records {
		// A character composed with Alt and the number pad comes when Alt is let go.
		if rec.eventType != keyEvent || rec.char == 0 || (rec.keyDown == 0 && rec.key != vkMenu) {
			continue
		}
		for range max(rec.repeat, 1) {
			c := rune(rec.char)
			if utf16.IsSurrogate(c) {
				if c < 0xdc00 {
					r.high = c
					continue
				}
				c = utf16.DecodeRune(r.high, c)
			}
			r.high = 0
			out = utf8.AppendRune(out, c)
		}
	}
	return out
}

func (r *reader) wake() { _ = windows.SetEvent(r.stopped) }

func (r *reader) close() { _ = windows.CloseHandle(r.stopped) }
