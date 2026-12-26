package shell

import (
	"context"
	"time"
)

// branchEvery is how often the branch is read again.
const branchEvery = 5 * time.Second

// gitBranch is the branch the project is on.
type gitBranch struct {
	name           string // the last one read
	reading, again bool   // a read is under way, and one more is wanted
}

// wanted reports whether a read is to be started: with one under way, another
// follows it.
func (b *gitBranch) wanted() bool {
	if b.reading {
		b.again = true
		return false
	}
	b.reading = true
	return true
}

// read takes what a read gave, and reports whether another is to be started and
// whether the branch is a new one.
func (b *gitBranch) read(name string) (again, changed bool) {
	again, changed = b.again, name != b.name
	b.reading, b.again, b.name = false, false, name
	return again, changed
}

// watchBranch reads the branch for the first screen, and then every so often.
func (s *shell) watchBranch() {
	if s.Branch == nil {
		return
	}
	s.branch.name = s.Branch()
	s.aside(func(ctx context.Context, back comeBack) {
		again := time.NewTicker(branchEvery)
		defer again.Stop()
		for {
			select {
			case <-again.C:
				back(func(s *shell) outcome {
					s.readBranch()
					return unchanged
				})
			case <-ctx.Done():
				return
			}
		}
	})
}

// readBranch reads the branch apart, one read at a time.
func (s *shell) readBranch() {
	if s.Branch == nil || !s.branch.wanted() {
		return
	}
	read := s.Branch
	s.aside(func(_ context.Context, back comeBack) {
		name := read()
		back(func(s *shell) outcome { return s.branchRead(name) })
	})
}

// branchRead takes what a read of the branch gave.
func (s *shell) branchRead(name string) outcome {
	again, changed := s.branch.read(name)
	if again {
		s.readBranch()
	}
	if !changed {
		return unchanged
	}
	return redraw
}
