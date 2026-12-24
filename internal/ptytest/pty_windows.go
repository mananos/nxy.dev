package ptytest

import (
	"errors"
	"io"
	"os"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Session is a program running in a simulated terminal.
type Session struct {
	screen
	console windows.Handle
	in      *os.File // what is typed
	out     *os.File // what the program writes
	process windows.Handle
	read    chan struct{} // closed once its output ended
}

// Start runs argv in a terminal of its own of cols by rows, adding env to the
// environment.
func Start(argv, env []string, cols, rows int) (*Session, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, err
	}
	// The console keeps its own handles of these ends.
	defer windows.CloseHandle(inR)
	defer windows.CloseHandle(outW)
	s := &Session{in: os.NewFile(uintptr(inW), "pty-in"), out: os.NewFile(uintptr(outR), "pty-out"), read: make(chan struct{})}
	if err := windows.CreatePseudoConsole(coord(cols, rows), inR, outW, 0, &s.console); err != nil {
		_ = s.in.Close()
		_ = s.out.Close()
		return nil, err
	}
	s.size(cols, rows)
	// Read from the start: the console blocks when nobody takes its output.
	go func() {
		defer close(s.read)
		_, _ = io.Copy(&s.screen, s.out)
	}()
	process, err := spawn(s.console, argv, env)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.process = process
	return s, nil
}

func coord(cols, rows int) windows.Coord {
	return windows.Coord{X: int16(cols), Y: int16(rows)}
}

func spawn(console windows.Handle, argv, env []string) (windows.Handle, error) {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attrs.Delete()
	// The attribute takes the handle itself as the pointer.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		*(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		return 0, err
	}
	var block []uint16
	for _, v := range append(os.Environ(), env...) {
		block = append(append(block, utf16.Encode([]rune(v))...), 0)
	}
	block = append(block, 0)
	si := windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	// Without this a parent whose output is redirected, as under go test, hands
	// its own handles to the child. Left empty, the console gives its own.
	si.Flags = windows.STARTF_USESTDHANDLES
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, line, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		&block[0], nil, &si.StartupInfo, &pi); err != nil {
		return 0, err
	}
	_ = windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

// Send types text.
func (s *Session) Send(text string) error {
	_, err := s.in.WriteString(text)
	return err
}

// Resize changes the size of the terminal.
func (s *Session) Resize(cols, rows int) error {
	s.size(cols, rows) // first, for what is drawn at the new size
	return windows.ResizePseudoConsole(s.console, coord(cols, rows))
}

// Wait waits for the program to leave and gives its exit code.
func (s *Session) Wait(timeout time.Duration) (int, error) {
	got, err := windows.WaitForSingleObject(s.process, uint32(timeout.Milliseconds()))
	if err != nil {
		return -1, err
	}
	if got != windows.WAIT_OBJECT_0 {
		return -1, errors.New("ptytest: the program did not leave")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(s.process, &code); err != nil {
		return -1, err
	}
	return int(code), nil
}

// Close kills the program, if it is still there, and the terminal.
func (s *Session) Close() {
	if s.process != 0 {
		_ = windows.TerminateProcess(s.process, 1)
		_, _ = windows.WaitForSingleObject(s.process, windows.INFINITE)
		_ = windows.CloseHandle(s.process)
		s.process = 0
	}
	windows.ClosePseudoConsole(s.console)
	_ = s.in.Close()
	<-s.read
	_ = s.out.Close()
}
