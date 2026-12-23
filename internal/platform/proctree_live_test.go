package platform

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// startEcho starts the "echo" role (see TestMain), which has a grandchild holding
// its stdout and stderr, and returns it with that grandchild's pid.
func startEcho(t *testing.T, env ...string) (*Tree, *bufio.Reader, int) {
	t.Helper()
	file := t.TempDir() + "/pid"
	tree, err := StartTree(TreeSpec{
		Dir:  filepathDir(file),
		Argv: []string{os.Args[0]},
		Env:  append([]string{"NXY_PT_ROLE=echo", "NXY_PT_FILE=" + file}, env...),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tree.Kill)
	return tree, bufio.NewReader(tree.Stdout), readGrandchild(t, file)
}

func send(t *testing.T, tree *Tree, line string) {
	t.Helper()
	if _, err := io.WriteString(tree.Stdin, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func expect(t *testing.T, r *bufio.Reader, want string) {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		s, _ := r.ReadString('\n')
		got <- s
	}()
	select {
	case s := <-got:
		if strings.TrimSpace(s) != want {
			t.Fatalf("got %q, want %q", s, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no answer, want %q", want)
	}
}

// drain reads stdout to its end.
func drain(t *testing.T, r io.Reader) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		got <- string(b)
	}()
	select {
	case s := <-got:
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("stdout never ended")
		return ""
	}
}

func waitDone(t *testing.T, tree *Tree) {
	t.Helper()
	select {
	case <-tree.Done:
	case <-time.After(10 * time.Second):
		t.Fatal("Done never closed")
	}
}

func TestStartTree(t *testing.T) {
	t.Run("round trip while alive", func(t *testing.T) {
		tree, r, _ := startEcho(t)
		for _, line := range []string{"one", "two"} {
			send(t, tree, line)
			expect(t, r, "got "+line)
		}
		select {
		case <-tree.Done:
			t.Fatal("Done closed with the process alive")
		default:
		}
		if e := tree.Exit(); e != -1 {
			t.Fatalf("exit %d before Done", e)
		}
	})
	t.Run("close stdin", func(t *testing.T) {
		tree, r, pid := startEcho(t)
		if err := tree.Stdin.Close(); err != nil {
			t.Fatal(err)
		}
		waitDone(t, tree)
		drain(t, r)
		if e := tree.Exit(); e != 0 {
			t.Fatalf("exit %d", e)
		}
		waitDead(t, pid)
	})
	t.Run("kill and kill again", func(t *testing.T) {
		tree, r, pid := startEcho(t, "NXY_PT_GROUP=1")
		tree.Kill()
		tree.Kill()
		waitDone(t, tree)
		tree.Kill()
		drain(t, r)
		if e := tree.Exit(); e == 0 {
			t.Fatal("exit 0 after Kill")
		}
		waitDead(t, pid)
	})
	t.Run("exit with a grandchild holding stdout", func(t *testing.T) {
		tree, r, pid := startEcho(t)
		send(t, tree, "exit")
		waitDone(t, tree)
		// What the process wrote before leaving is still there to be read.
		if out := drain(t, r); strings.TrimSpace(out) != "bye" {
			t.Fatalf("stdout %q", out)
		}
		if e := tree.Exit(); e != 3 {
			t.Fatalf("exit %d", e)
		}
		s := tree.Stderr()
		if len(s) != 4096 || !strings.HasSuffix(s, "last words") {
			t.Fatalf("stderr len %d, end %q", len(s), s[max(0, len(s)-20):])
		}
		waitDead(t, pid)
	})
	t.Run("kill with stdout unread", func(t *testing.T) {
		tree, _, pid := startEcho(t, "NXY_PT_GROUP=1")
		send(t, tree, "flood")
		time.Sleep(200 * time.Millisecond)
		tree.Kill()
		waitDone(t, tree)
		waitDead(t, pid)
	})
	t.Run("cannot start", func(t *testing.T) {
		for _, argv := range [][]string{nil, {t.TempDir() + "/missing"}} {
			if tree, err := StartTree(TreeSpec{Argv: argv}); err == nil {
				tree.Kill()
				t.Fatalf("argv %v: want error", argv)
			}
		}
	})
	t.Run("parent killed hard", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("job object only")
		}
		file := t.TempDir() + "/pid"
		h := exec.Command(os.Args[0])
		h.Env = append(os.Environ(), "NXY_PT_ROLE=starttree", "NXY_PT_FILE="+file)
		if err := h.Start(); err != nil {
			t.Fatal(err)
		}
		pid := readGrandchild(t, file)
		_ = h.Process.Kill()
		_, _ = h.Process.Wait()
		waitDead(t, pid)
	})
}
