package platform

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// treeGrace is how long a process that already left gets to release its pipes.
const treeGrace = 3 * time.Second

// Tree is a live process started by StartTree, to be conversed with.
type Tree struct {
	// Stdin feeds the process; closing it is how the process is asked to leave.
	Stdin io.WriteCloser
	// Stdout ends once the tree is gone; read it promptly, as it is closed a few
	// seconds after Done. Not reading it never keeps Kill or Done from working.
	Stdout io.ReadCloser
	// Done closes once the process left and its descendants were killed.
	Done <-chan struct{}

	mu     sync.Mutex
	tree   *procTree // nil once released
	exit   int
	stderr lockedTail
}

// StartTree is RunTree for a process that stays up: it runs argv directly inside a
// process tree that is killed by Kill and swept once the process exits, so no
// descendant outlives it. On Windows the job also dies with nxy itself. Elsewhere
// each tree has a variable of its own in its environment, NXY_TREE_<random>=1:
// on Linux a descendant that took a group of its own and lost its parents is
// found by it in /proc, so only one that dropped it from its environment (or
// whose environment cannot be read) escapes. macOS has no /proc, and there such
// an orphan is still out of reach. The caller must end the tree, by Kill or by
// closing Stdin if the process honors that.
func StartTree(spec TreeSpec) (*Tree, error) {
	if len(spec.Argv) == 0 {
		return nil, errors.New("starttree: empty argv")
	}
	c := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	c.Dir = spec.Dir
	// A name of its own, not a value: a tree inside another keeps both marks.
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	mark := "NXY_TREE_" + hex.EncodeToString(id) + "=1"
	// c.Environ keeps the PWD that exec sets for Dir.
	c.Env = append(append(c.Environ(), spec.Env...), mark)
	done := make(chan struct{})
	t := &Tree{Done: done, exit: -1, stderr: lockedTail{w: tailWriter{keep: 4096}}}
	c.Stderr = &t.stderr
	c.WaitDelay = treeGrace
	// Our own pipe for stdout: with one of exec's, Wait would either hang on a
	// reader that stopped or close it with output still unread.
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c.Stdout = w
	in, err := c.StdinPipe()
	if err == nil {
		treePrepare(c)
		err = c.Start()
	}
	_ = w.Close() // the child has its own handle
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	tree, err := treeAttach(c, mark)
	if err != nil {
		_ = c.Process.Kill()
		_ = c.Wait()
		_ = r.Close()
		return nil, err
	}
	t.Stdin, t.Stdout, t.tree = in, r, tree
	go func() {
		_ = c.Wait()
		t.mu.Lock()
		_ = t.tree.kill() // final sweep, always
		t.tree.close()
		t.tree = nil
		t.exit = c.ProcessState.ExitCode()
		t.mu.Unlock()
		close(done)
		// The sweep ends stdout by itself; this is for a descendant that escaped
		// its process group and still holds it.
		time.AfterFunc(treeGrace, func() { _ = r.Close() })
	}()
	return t, nil
}

// Kill kills the whole tree. It can be repeated, and does nothing after Done.
func (t *Tree) Kill() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tree != nil {
		_ = t.tree.kill()
	}
}

// Exit is the exit code of the process, or -1 before Done or if a signal ended it.
func (t *Tree) Exit() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.exit
}

// Stderr is the tail of what the process wrote to stderr so far.
func (t *Tree) Stderr() string {
	t.stderr.mu.Lock()
	defer t.stderr.mu.Unlock()
	return t.stderr.w.String()
}

// lockedTail is a tailWriter that can be read while it is written.
type lockedTail struct {
	mu sync.Mutex
	w  tailWriter
}

func (l *lockedTail) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
