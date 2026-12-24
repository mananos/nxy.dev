package ptytest

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Session is a program running in a simulated terminal.
type Session struct {
	screen
	master *os.File
	cmd    *exec.Cmd
	done   chan struct{} // closed once the program left
	read   chan struct{} // closed once its output ended
}

// Start runs argv in a terminal of its own of cols by rows, adding env to the
// environment.
func Start(argv, env []string, cols, rows int) (*Session, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	s := &Session{master: master, done: make(chan struct{}), read: make(chan struct{})}
	slave, err := openSlave(master)
	if err == nil {
		defer slave.Close()
		err = s.Resize(cols, rows)
	}
	if err == nil {
		s.cmd = exec.Command(argv[0], argv[1:]...)
		s.cmd.Env = append(os.Environ(), env...)
		s.cmd.Stdin, s.cmd.Stdout, s.cmd.Stderr = slave, slave, slave
		s.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		err = s.cmd.Start()
	}
	if err != nil {
		_ = master.Close()
		return nil, err
	}
	go func() {
		defer close(s.read)
		_, _ = io.Copy(&s.screen, master) // ends with an error once nobody has the slave
	}()
	go func() {
		defer close(s.done)
		_ = s.cmd.Wait()
	}()
	return s, nil
}

func openSlave(master *os.File) (*os.File, error) {
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		return nil, err
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		return nil, err
	}
	return os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
}

// Send types text.
func (s *Session) Send(text string) error {
	_, err := s.master.WriteString(text)
	return err
}

// Resize changes the size of the terminal.
func (s *Session) Resize(cols, rows int) error {
	s.size(cols, rows) // first, for what is drawn at the new size
	return unix.IoctlSetWinsize(int(s.master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
}

// Wait waits for the program to leave and gives its exit code.
func (s *Session) Wait(timeout time.Duration) (int, error) {
	select {
	case <-s.done:
	case <-time.After(timeout):
		return -1, errors.New("ptytest: the program did not leave")
	}
	select {
	case <-s.read:
	case <-time.After(timeout):
		return -1, errors.New("ptytest: the output did not end")
	}
	return s.cmd.ProcessState.ExitCode(), nil
}

// Close kills the program, if it is still there, and the terminal.
func (s *Session) Close() {
	_ = s.cmd.Process.Kill()
	<-s.done
	_ = s.master.Close()
	<-s.read
}
