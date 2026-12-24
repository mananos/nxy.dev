package platform

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary re-executes itself in roles: "parent" starts a grandchild and
// writes its pid to a file, "sleep" is the grandchild, "runtree" calls RunTree on
// a parent and "starttree" calls StartTree on an "echo" (both stand-ins for nxy
// being killed hard), and "echo" is a process to converse with.
func TestMain(m *testing.M) {
	switch os.Getenv("NXY_PT_ROLE") {
	case "attached":
		if err := os.WriteFile("got", []byte(os.Getenv("NXY_PT_VALUE")), 0o644); err != nil {
			os.Exit(2)
		}
		os.Exit(7)
	case "echo":
		echoRole()
	case "starttree":
		if _, err := StartTree(TreeSpec{Argv: []string{os.Args[0]}, Env: []string{"NXY_PT_ROLE=echo"}}); err != nil {
			os.Exit(2)
		}
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	case "lockhold":
		lockHoldRole()
	case "sleep":
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	case "parent":
		gc := exec.Command(os.Args[0])
		gc.Env = append(os.Environ(), "NXY_PT_ROLE=sleep")
		if err := gc.Start(); err != nil {
			os.Exit(2)
		}
		_ = os.WriteFile(os.Getenv("NXY_PT_FILE"), []byte(strconv.Itoa(gc.Process.Pid)), 0o644)
		if os.Getenv("NXY_PT_EXIT") == "1" {
			os.Exit(0)
		}
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	case "runtree":
		_, _ = RunTree(context.Background(), TreeSpec{
			Argv: []string{os.Args[0]},
			Env:  []string{"NXY_PT_ROLE=parent"},
		})
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// lockHoldRole takes the lock of NXY_PT_LOCK, starts a child when NXY_PT_FILE
// asks for its pid, says it is ready and waits to be killed.
func lockHoldRole() {
	l, err := TryLock(os.Getenv("NXY_PT_LOCK"))
	if err != nil {
		os.Exit(2)
	}
	if f := os.Getenv("NXY_PT_FILE"); f != "" {
		gc := exec.Command(os.Args[0])
		gc.Env = append(os.Environ(), "NXY_PT_ROLE=sleep")
		if err := gc.Start(); err != nil {
			os.Exit(2)
		}
		_ = os.WriteFile(f, []byte(strconv.Itoa(gc.Process.Pid)), 0o644)
	}
	_ = os.WriteFile(os.Getenv("NXY_PT_READY"), []byte("ready"), 0o644)
	time.Sleep(5 * time.Minute)
	runtime.KeepAlive(l)
	os.Exit(0)
}

// echoRole starts a grandchild that holds stdout and stderr open, then answers
// stdin line by line until it closes.
func echoRole() {
	gc := exec.Command(os.Args[0])
	gc.Env = append(os.Environ(), "NXY_PT_ROLE=sleep")
	gc.Stdout, gc.Stderr = os.Stdout, os.Stderr
	if os.Getenv("NXY_PT_GROUP") == "1" {
		ownGroup(gc)
	}
	if err := gc.Start(); err != nil {
		os.Exit(2)
	}
	_ = os.WriteFile(os.Getenv("NXY_PT_FILE"), []byte(strconv.Itoa(gc.Process.Pid)), 0o644)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		switch line := in.Text(); line {
		case "exit":
			fmt.Println("bye")
			fmt.Fprint(os.Stderr, strings.Repeat("x", 10000)+"last words")
			os.Exit(3)
		case "flood":
			for {
				fmt.Println(strings.Repeat("y", 1024))
			}
		case "pid":
			fmt.Println(os.Getpid())
		case "marks":
			fmt.Println(strings.Join(treeMarks(), " "))
		default:
			fmt.Println("got " + line)
		}
	}
	os.Exit(0)
}

// treeMarks is the StartTree marks in this process's environment.
func treeMarks() []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "NXY_TREE_") {
			out = append(out, kv)
		}
	}
	return out
}

func readGrandchild(t *testing.T, file string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(file); err == nil && len(b) > 0 {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err == nil {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("grandchild pid never written")
	return 0
}

func waitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !pidAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
	t.Fatalf("grandchild %d still alive", pid)
}

func treeSpec(file string, exit bool) TreeSpec {
	env := []string{"NXY_PT_ROLE=parent", "NXY_PT_FILE=" + file}
	if exit {
		env = append(env, "NXY_PT_EXIT=1")
	}
	return TreeSpec{Dir: filepathDir(file), Argv: []string{os.Args[0]}, Env: env, Keep: 1024}
}

func filepathDir(f string) string {
	i := strings.LastIndexAny(f, `/\`)
	return f[:i]
}

func TestProcTree(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		file := t.TempDir() + "/pid"
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		defer cancel()
		_, err := RunTree(ctx, treeSpec(file, false))
		if err == nil {
			t.Fatal("want ctx error")
		}
		waitDead(t, readGrandchild(t, file))
	})
	t.Run("cancel", func(t *testing.T) {
		file := t.TempDir() + "/pid"
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			readGrandchild(t, file)
			cancel()
		}()
		_, err := RunTree(ctx, treeSpec(file, false))
		if err == nil {
			t.Fatal("want ctx error")
		}
		waitDead(t, readGrandchild(t, file))
	})
	t.Run("normal exit", func(t *testing.T) {
		file := t.TempDir() + "/pid"
		res, err := RunTree(context.Background(), treeSpec(file, true))
		if err != nil || res.Exit != 0 {
			t.Fatalf("exit %d err %v", res.Exit, err)
		}
		waitDead(t, readGrandchild(t, file))
	})
	t.Run("stdout and stderr apart", func(t *testing.T) {
		res, err := RunTree(context.Background(), TreeSpec{
			Argv:  shellEcho(),
			Stdin: "",
			Keep:  1024,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.Stdout, "out") || strings.Contains(res.Stdout, "err") || !strings.Contains(res.Stderr, "err") {
			t.Fatalf("stdout %q stderr %q", res.Stdout, res.Stderr)
		}
	})
	t.Run("parent killed hard", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("job object only")
		}
		file := t.TempDir() + "/pid"
		h := exec.Command(os.Args[0])
		h.Env = append(os.Environ(), "NXY_PT_ROLE=runtree", "NXY_PT_FILE="+file)
		if err := h.Start(); err != nil {
			t.Fatal(err)
		}
		pid := readGrandchild(t, file)
		_ = h.Process.Kill()
		_, _ = h.Process.Wait()
		waitDead(t, pid)
	})
}

func shellEcho() []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/c", "echo out& echo err 1>&2"}
	}
	return []string{"sh", "-c", "echo out; echo err >&2"}
}
