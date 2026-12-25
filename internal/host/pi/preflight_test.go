package pi

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

func TestPreflight(t *testing.T) {
	const engines = `{"version":"1.10.0","engines":{"node":">=22.19.0"}}`
	setup := func(t *testing.T, packageJSON, node string) {
		t.Helper()
		dir := t.TempDir()
		if packageJSON != "" {
			dir, _ = npmDir(t, packageJSON)
		}
		t.Setenv("NXY_PI", "")
		t.Setenv("PATH", dir)
		t.Setenv("NXY_HOME", t.TempDir())
		lookPath = func(name string) (string, error) {
			if name != "node" {
				return exec.LookPath(name)
			}
			if node == "" {
				return "", exec.ErrNotFound
			}
			return "node", nil
		}
		nodeVersion = func(string) (string, error) { return node, nil }
		old := realNodeVersion
		t.Cleanup(func() { lookPath, nodeVersion = exec.LookPath, old })
	}
	// says checks that the text tells what is missing and what to run, and
	// names no provider.
	says := func(t *testing.T, err error, want error, words ...string) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
		for _, w := range words {
			if !strings.Contains(es.Error(err), w) {
				t.Errorf("err = %q, want it to say %q", err, w)
			}
		}
		for _, name := range []string{"claude", "anthropic", "openai", "gemini", "google"} {
			if strings.Contains(strings.ToLower(es.Error(err)), name) {
				t.Errorf("err = %q names %q", err, name)
			}
		}
	}

	for _, c := range []struct {
		name, packageJSON, node string
		want                    error
		says                    []string
	}{
		{"no Pi", "", "v22.19.0", ErrNoPi, []string{"npm i -g @earendil-works/pi-coding-agent"}},
		{"old Pi", pkgJSON("1.9.9"), "v22.19.0", ErrOldPi, []string{"1.9.9", "npm i -g @earendil-works/pi-coding-agent@1.11.0"}},
		{"no node", engines, "", ErrNoNode, []string{"https://nodejs.org", "node --version"}},
		{"old node", engines, "v20.11.1", ErrOldNode, []string{"20.11.1", "22.19.0", "https://nodejs.org"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, c.packageJSON, c.node)
			_, err := Open(Options{Dir: t.TempDir(), Words: es})
			says(t, err, c.want, c.says...)
		})
	}

	t.Run("neither Pi nor node: both are said", func(t *testing.T) {
		setup(t, "", "")
		_, err := Open(Options{Dir: t.TempDir(), Words: es})
		says(t, err, ErrNoPi, "npm i -g")
		says(t, err, ErrNoNode, "https://nodejs.org")
	})

	t.Run("a node that is new enough", func(t *testing.T) {
		for _, v := range []string{"v22.19.0", "v26.15.0"} {
			setup(t, engines, v)
			if _, err := Locate(); err != nil {
				t.Errorf("%s: %v", v, err)
			}
		}
	})

	t.Run("no permissions", func(t *testing.T) {
		says(t, noPermissions(errors.New("no cargó")), ErrNoPermissions, "no cargó", "npm i -g @earendil-works/pi-coding-agent@1.11.0")
	})

	t.Run("no session file", func(t *testing.T) {
		_, err := Open(Options{Dir: t.TempDir(), Words: es, Session: "no-esta.jsonl"})
		says(t, err, ErrNoSession, "no-esta.jsonl", "nxy shell --resume")
	})

	t.Run("no reply", func(t *testing.T) {
		c := open(t, Options{timeout: 2 * time.Second})
		says(t, c.s.Send("mudo"), ErrNoReply, "salí con /exit", "nxy shell --continue")
	})

	t.Run("no provider", func(t *testing.T) {
		c := open(t, Options{Env: []string{fakeModeVar + "=sin modelos"}})
		says(t, c.s.Preflight(), ErrNoProvider, "/login")
	})

	t.Run("with a provider", func(t *testing.T) {
		if err := open(t, Options{}).s.Preflight(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPreflightParallel(t *testing.T) {
	slow := func(t *testing.T) {
		t.Helper()
		old := controlTimeout
		controlTimeout = time.Minute
		t.Cleanup(func() { controlTimeout = old })
	}
	// runs is how many times the fake claude ran.
	runs := func(t *testing.T, log string) int {
		t.Helper()
		data, err := os.ReadFile(log)
		if errors.Is(err, fs.ErrNotExist) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(data), "\n")
	}

	t.Run("claude is asked while Pi starts", func(t *testing.T) {
		slow(t)
		t.Setenv(fakeMeetVar, t.TempDir())
		c := open(t, Options{CheckLogin: true, Env: []string{fakeModeVar + "=solo puente"}})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Preflight(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a hung claude of another provider is cut", func(t *testing.T) {
		slow(t)
		lock := filepath.Join(t.TempDir(), "claude.lock")
		t.Setenv(fakeClaudeLockVar, lock)
		t.Setenv(fakeClaudeVar, "cuelga")
		for _, preflight := range []bool{true, false} {
			_ = os.Remove(lock + lockTaken)
			c := open(t, Options{CheckLogin: true})
			if !appears(lock + lockTaken) {
				t.Fatal("claude did not start")
			}
			start := time.Now()
			if preflight {
				if err := c.s.Preflight(); err != nil {
					t.Fatal(err)
				}
			} else if err := c.s.Close(); err != nil { // closing cuts it too
				t.Fatal(err)
			}
			if took := time.Since(start); took > 20*time.Second {
				t.Fatalf("took %v", took)
			}
			held, err := platform.TryLock(lock)
			for end := time.Now().Add(10 * time.Second); err != nil && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
				held, err = platform.TryLock(lock)
			}
			if err != nil {
				t.Fatalf("claude is still alive: %v", err)
			}
			_ = held.Unlock()
		}
	})

	t.Run("without CheckLogin it runs in Preflight", func(t *testing.T) {
		log := filepath.Join(t.TempDir(), "claude.jsonl")
		t.Setenv(fakeClaudeLogVar, log)
		t.Setenv(fakeClaudeVar, "fuera")
		c := open(t, Options{Env: []string{fakeModeVar + "=solo puente"}})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second) // time for one that should not have started
		if n := runs(t, log); n != 0 {
			t.Fatalf("claude ran %d times on opening", n)
		}
		if err := c.s.Preflight(); !errors.Is(err, ErrNoProvider) {
			t.Fatalf("err = %v", err)
		}
		if n := runs(t, log); n != 1 {
			t.Fatalf("claude ran %d times", n)
		}
	})

	t.Run("a Pi launched again does not repeat it", func(t *testing.T) {
		log := filepath.Join(t.TempDir(), "claude.jsonl")
		t.Setenv(fakeClaudeLogVar, log)
		c := open(t, Options{CheckLogin: true, Env: []string{fakeModeVar + "=solo puente"}})
		if err := c.s.Preflight(); err != nil {
			t.Fatal(err)
		}
		c.send("caete")
		c.until(ofType(chat.TurnEnded))
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if n := len(c.launches()); n != 2 {
			t.Fatalf("launches = %d", n)
		}
		if n := runs(t, log); n != 1 {
			t.Fatalf("claude ran %d times", n)
		}
	})
}
