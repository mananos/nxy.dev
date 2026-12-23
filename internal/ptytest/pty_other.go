//go:build !linux && !windows

package ptytest

import "time"

// Session is a program running in a simulated terminal; here there is none.
type Session struct{ screen }

// Start always fails with ErrUnsupported.
func Start(argv, env []string, cols, rows int) (*Session, error) { return nil, ErrUnsupported }

// Send types text.
func (s *Session) Send(string) error { return ErrUnsupported }

// Resize changes the size of the terminal.
func (s *Session) Resize(cols, rows int) error { return ErrUnsupported }

// Wait waits for the program to leave and gives its exit code.
func (s *Session) Wait(time.Duration) (int, error) { return -1, ErrUnsupported }

// Close kills the program and the terminal.
func (s *Session) Close() {}
