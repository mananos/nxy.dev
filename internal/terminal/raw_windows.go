package terminal

import (
	"errors"
	"io"
	"os"
	"regexp"
	"runtime"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

const utf8CodePage = 65001

// Of the window of the console: the index of GetSystemMetrics for the width of
// a scroll bar (SM_CXVSCROLL) and the awareness of a screen for each monitor
// (-4).
const (
	verticalScrollWidth = 2
	perMonitorAware     = ^uintptr(3)
)

// x/sys does not wrap these.
var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	readConsoleInput  = kernel32.NewProc("ReadConsoleInputW")
	numberInputEvents = kernel32.NewProc("GetNumberOfConsoleInputEvents")
	getAsyncKeyState  = user32.NewProc("GetAsyncKeyState")

	getConsoleWindow             = kernel32.NewProc("GetConsoleWindow")
	getCurrentConsoleFont        = kernel32.NewProc("GetCurrentConsoleFont")
	getClientRect                = user32.NewProc("GetClientRect")
	getSystemMetrics             = user32.NewProc("GetSystemMetrics")
	setThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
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
	keyEvent  = 1
	vkReturn  = 0x0d
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12 // Alt

	// of control: the keys held
	altPressed   = 0x01 | 0x02
	ctrlPressed  = 0x04 | 0x08
	shiftPressed = 0x10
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

// allowColors turns on the sequences of the console, which may not take them.
func allowColors(out *os.File) (func(), bool) {
	h := windows.Handle(out.Fd())
	var before uint32
	if windows.GetConsoleMode(h, &before) != nil ||
		windows.SetConsoleMode(h, before|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return func() {}, false
	}
	return func() { _ = windows.SetConsoleMode(h, before) }, true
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

// lookAtWindow reads the window of the console of out. What cannot be known is
// left empty.
func lookAtWindow(out *os.File) consoleWindow {
	var w consoleWindow
	found, _, _ := getConsoleWindow.Call()
	hwnd := windows.HWND(found)
	if hwnd == 0 || !windows.IsWindowVisible(hwnd) {
		return w
	}
	var class [64]uint16
	if _, err := windows.GetClassName(hwnd, &class[0], int32(len(class))); err != nil {
		return w
	}
	w.class = windows.UTF16ToString(class[:])

	// CONSOLE_FONT_INFO: the letter is given in the pixels of the screen
	var font struct {
		index uint32
		size  windows.Coord
	}
	if ok, _, _ := getCurrentConsoleFont.Call(out.Fd(), 0, uintptr(unsafe.Pointer(&font))); ok == 0 {
		return w
	}
	w.letterWidth, w.letterHeight = int(font.size.X), int(font.size.Y)

	// and the area has to be in them too: on a scaled screen a program that does
	// not say it knows is given smaller ones
	if setThreadDpiAwarenessContext.Find() == nil {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		before, _, _ := setThreadDpiAwarenessContext.Call(perMonitorAware)
		if before != 0 {
			defer func() { _, _, _ = setThreadDpiAwarenessContext.Call(before) }()
		}
	}
	var area windows.Rect
	if ok, _, _ := getClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&area))); ok == 0 {
		return w
	}
	w.width, w.height = int(area.Right-area.Left), int(area.Bottom-area.Top)
	bar, _, _ := getSystemMetrics.Call(verticalScrollWidth)
	w.bar = int(bar)
	return w
}

// reader takes the key events of the console. Reading it as a file or with
// ReadConsole would block on events that carry no text, with no way to cancel,
// and as a file it also loses what is not ASCII.
type reader struct {
	in      *os.File
	stopped windows.Handle // event set by wake
	high    rune           // first half of a surrogate pair still alone
	pasting bool           // between the two marks of a paste
	tail    []byte         // the last bytes read, where a mark is looked for
}

// The marks a terminal puts around what is pasted, and Enter with Shift as the
// terminals that tell it apart send it.
const (
	pasteStart = "\x1b[200~"
	pasteStop  = "\x1b[201~"
	shiftEnter = "\x1b[13;2u"
)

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
			// the console gives Enter the same character with Shift held; in a
			// paste it is left as it comes
			if c == '\r' && !r.pasting && shifted(rec) {
				out = append(out, shiftEnter...)
				continue
			}
			out = utf8.AppendRune(out, c)
			r.mark(byte(min(c, utf8.RuneSelf)))
		}
	}
	return out
}

// shifted reports whether an Enter was typed with Shift and no other modifier.
// The console of Windows, asked for VT input, gives the press of Enter without
// its key nor what was held: the keyboard is asked then.
func shifted(rec inputRecord) bool {
	held := rec.control & (shiftPressed | ctrlPressed | altPressed)
	switch rec.key {
	case vkReturn:
		return held == shiftPressed
	case 0:
		return held&(ctrlPressed|altPressed) == 0 && keyHeld(vkShift) && !keyHeld(vkControl) && !keyHeld(vkMenu)
	}
	return false
}

// keyHeld reports whether a key is down now. It is a variable for the tests.
var keyHeld = func(key int) bool {
	state, _, _ := getAsyncKeyState.Call(uintptr(key))
	return state&0x8000 != 0
}

// mark follows what is read to know whether it is a paste. A character that is
// not ASCII stands for any byte that is in no mark.
func (r *reader) mark(b byte) {
	r.tail = append(r.tail, b)
	if len(r.tail) > len(pasteStart) {
		r.tail = append(r.tail[:0], r.tail[1:]...)
	}
	switch string(r.tail) {
	case pasteStart:
		r.pasting = true
	case pasteStop:
		r.pasting = false
	}
}

func (r *reader) wake() { _ = windows.SetEvent(r.stopped) }

func (r *reader) close() { _ = windows.CloseHandle(r.stopped) }
