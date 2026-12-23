package platform

import (
	"errors"
	"os"
	"sync"
)

// ErrLocked says the lock is already held, by this process or by another.
var ErrLocked = errors.New("file is locked")

// FileLock is an exclusive lock on a file. The system releases it if the process
// dies.
type FileLock struct {
	mu sync.Mutex
	f  *os.File
}

// TryLock takes the lock of path without waiting, creating the file if needed.
// It returns ErrLocked when it is held. On Windows the lock is mandatory, so
// path must be a file of its own, not the one it guards.
func TryLock(path string) (*FileLock, error) {
	// os.OpenFile opens close-on-exec and not inheritable: a child never keeps
	// the lock.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return &FileLock{f: f}, nil
}

// Unlock releases the lock. Calling it again does nothing.
func (l *FileLock) Unlock() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := errors.Join(unlockFile(l.f), l.f.Close())
	l.f = nil
	return err
}
