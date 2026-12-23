package pi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// treeWait is how long there is for what a test of TestPiTree waits for.
const treeWait = time.Minute

// TestPiTree checks that nothing a command of the installed Pi started outlives
// its tree. It uses the RPC command bash, which calls no model and needs no
// account, and only runs on request: NXY_PI_TREE=1.
func TestPiTree(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("Kill", func(t *testing.T) {
		p := startSleep(t, install)
		p.tree.Kill()
		p.gone(t)
	})

	t.Run("Kill con Pi congelado", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("en Windows no hay SIGSTOP")
		}
		p := startSleep(t, install)
		if err := freeze(p.pi); err != nil {
			t.Fatal(err)
		}
		p.tree.Kill()
		p.gone(t)
	})

	t.Run("Pi muerto por SIGKILL", func(t *testing.T) {
		switch runtime.GOOS {
		case "windows":
			t.Skip("en Windows no hay SIGKILL")
		case "darwin":
			t.Skip("límite conocido: sin /proc no se alcanza a un huérfano con grupo propio")
		}
		p := startSleep(t, install)
		pi, err := os.FindProcess(p.pi)
		if err != nil {
			t.Fatal(err)
		}
		if err := pi.Kill(); err != nil {
			t.Fatal(err)
		}
		p.gone(t) // no Kill of the tree: the final sweep does it
	})
}

// sleeping is a Pi whose command bash is running a sleep.
type sleeping struct {
	tree  *platform.Tree
	sleep int
	pi    int // 0 on Windows
}

// startSleep launches Pi with no account nor configuration of the machine, asks
// it to run a long sleep and returns once that sleep is seen alive.
func startSleep(t *testing.T, install Install) sleeping {
	t.Helper()
	dir, agent := t.TempDir(), t.TempDir()
	tree, err := platform.StartTree(platform.TreeSpec{
		Dir:  dir,
		Argv: append(install.Argv(), "--mode", "rpc", "--no-session"),
		Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // runs before the folders are removed
		tree.Kill()
		select {
		case <-tree.Done:
		case <-time.After(treeWait):
			t.Error("the tree did not end")
		}
	})

	// $! of Git Bash is not a pid of Windows.
	script, want := "sleep 300 & echo $! $PPID; wait", 2
	if runtime.GOOS == "windows" {
		script, want = "sleep 300 & sleep 1; cat /proc/$!/winpid; wait", 1
	}
	line, err := json.Marshal(map[string]string{"id": "1", "type": "bash", "command": script})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tree.Stdin.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}

	type answer struct {
		line string // the first line of the output of the command
		err  string
	}
	answers := make(chan answer, 1)
	go func() { // reads to the end: Pi must never wait for its reader
		var out strings.Builder
		var last []byte
		told := false
		tell := func(a answer) {
			if !told {
				told = true
				answers <- a
			}
		}
		_ = readLines(tree.Stdout, func(record []byte) {
			if told {
				return
			}
			var r struct{ Type, Command, Delta string }
			if json.Unmarshal(record, &r) != nil {
				return
			}
			last = bytes.Clone(record)
			switch {
			case r.Type == "bash_execution_update":
				out.WriteString(r.Delta)
				if first, _, ok := strings.Cut(out.String(), "\n"); ok {
					tell(answer{line: first})
				}
			case r.Type == "response" && r.Command == "bash": // it ended too soon
				tell(answer{err: string(record)})
			}
		}, func() {})
		tell(answer{err: fmt.Sprintf("Pi closed its output; last record %s; stderr %s", last, tree.Stderr())})
	}()

	var got answer
	select {
	case got = <-answers:
	case <-time.After(treeWait):
		t.Fatalf("no output of the command; stderr %s", tree.Stderr())
	}
	if got.err != "" {
		t.Fatal(got.err)
	}
	var pids []int
	for _, field := range strings.Fields(got.line) {
		pid, err := strconv.Atoi(field)
		if err != nil || pid <= 1 {
			t.Fatalf("output %q is not pids", got.line)
		}
		pids = append(pids, pid)
	}
	if len(pids) != want {
		t.Fatalf("output %q, want %d pids", got.line, want)
	}
	p := sleeping{tree: tree, sleep: pids[0]}
	if want == 2 {
		p.pi = pids[1]
	}
	if !pidAlive(p.sleep) {
		t.Fatalf("the sleep %d is not running", p.sleep)
	}
	return p
}

// gone waits for the tree to end and its sleep to die. A sleep that survives
// fails the test and is killed, so none is left on the machine.
func (p sleeping) gone(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(treeWait)
	select {
	case <-p.tree.Done:
		deadline = time.Now().Add(10 * time.Second) // the sweep is over
	case <-time.After(treeWait):
		t.Error("the tree did not end")
	}
	for pidAlive(p.sleep) {
		if time.Now().After(deadline) {
			t.Errorf("the sleep %d is still alive", p.sleep)
			if left, err := os.FindProcess(p.sleep); err == nil {
				_ = left.Kill()
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
