package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary also acts as the fake claude: a copy of it named claude sits on PATH and
// NXY_FAKE_CLAUDE picks the behaviour. NXY_FAKE_LOG gets one JSON line per run and NXY_FAKE_ANSWER
// is what it answers.
func fakeClaudeWanted() bool {
	return os.Getenv("NXY_FAKE_CLAUDE") != "" && strings.HasPrefix(strings.ToLower(filepath.Base(os.Args[0])), "claude")
}

type fakeSeen struct {
	Args  []string
	Stdin string
}

func fakeClaude() {
	in, _ := io.ReadAll(os.Stdin)
	if log := os.Getenv("NXY_FAKE_LOG"); log != "" {
		b, _ := json.Marshal(fakeSeen{Args: os.Args[1:], Stdin: string(in)})
		if f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.Write(append(b, '\n'))
			f.Close()
		}
	}
	switch os.Getenv("NXY_FAKE_CLAUDE") {
	case "sleep":
		time.Sleep(5 * time.Minute)
	case "hang":
		gc := exec_(os.Args[0], "NXY_FAKE_CLAUDE=sleep")
		if gc == nil {
			os.Exit(2)
		}
		_ = os.WriteFile(os.Getenv("NXY_FAKE_LOG")+".pid", []byte(strconv.Itoa(gc.Pid)), 0o644)
		time.Sleep(5 * time.Minute)
	case "noquota":
		out, _ := json.Marshal(map[string]any{"type": "result", "is_error": true, "result": "Claude AI usage limit reached|1700000000"})
		os.Stdout.Write(out)
		os.Exit(1)
	case "bad":
		out, _ := json.Marshal(map[string]any{"type": "result", "is_error": false, "result": "no es JSON", "num_turns": 1})
		os.Stdout.Write(out)
	default:
		out, _ := json.Marshal(map[string]any{
			"type": "result", "is_error": false, "result": os.Getenv("NXY_FAKE_ANSWER"), "num_turns": 1,
			"usage":      map[string]any{"input_tokens": 100, "output_tokens": 50},
			"modelUsage": map[string]any{"claude-sonnet-4-5": map[string]any{}},
		})
		os.Stdout.Write(out)
	}
	os.Exit(0)
}

func exec_(bin, env string) *os.Process {
	c := exec.Command(bin)
	c.Env = append(os.Environ(), env)
	if err := c.Start(); err != nil {
		return nil
	}
	return c.Process
}

// lensWorld is a feature at the review step with a fake claude on PATH. engine "" leaves the default.
func lensWorld(t *testing.T, mode, engine string) (repo, id, log string) {
	t.Helper()
	repo, id = affectedFeature(t, "test -f done.txt")
	if engine != "" {
		mustWrite(t, filepath.Join(repo, ".nxy", "config.json"), `{"review":{"engine":"`+engine+`"}}`)
	}
	dir := t.TempDir()
	name := "claude"
	if runtime.GOOS == "windows" {
		name = "claude.exe"
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o755); err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(t.TempDir(), "claude.log")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("NXY_FAKE_CLAUDE", mode)
	t.Setenv("NXY_FAKE_LOG", log)
	t.Setenv("NXY_FAKE_ANSWER", baseClean)
	if code, out, errb := runCmd(t, "", "affected", "--feature", id); code != 0 {
		t.Fatalf("affected: code %d, out %q, err %q", code, out, errb)
	}
	return repo, id, log
}

func fakeRuns(t *testing.T, log string) []fakeSeen {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		return nil
	}
	var out []fakeSeen
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var s fakeSeen
		if err := json.Unmarshal([]byte(l), &s); err != nil {
			t.Fatalf("log line %q: %v", l, err)
		}
		out = append(out, s)
	}
	return out
}

func TestReviewLenses(t *testing.T) {
	t.Run("saves every lens, uses the frontmatter model and effort and prints the next step", func(t *testing.T) {
		repo, id, log := lensWorld(t, "ok", "claude-p")
		code, out, errb := runCmd(t, "", "review", "lenses", "--feature", id)
		if code != 0 || !strings.Contains(out, "lente base: guardada") || !strings.Contains(out, "Listo") {
			t.Fatalf("lenses: code %d, out %q, err %q", code, out, errb)
		}
		runs := fakeRuns(t, log)
		if len(runs) != 1 {
			t.Fatalf("claude ran %d times, want 1", len(runs))
		}
		args := strings.Join(runs[0].Args, " ")
		// agents/reviewer-quick.md: model sonnet, effort medium
		if !strings.Contains(args, "--model sonnet") || !strings.Contains(args, "--effort medium") {
			t.Errorf("model and effort are not the frontmatter ones: %s", args)
		}
		if !strings.Contains(runs[0].Stdin, "R1") {
			t.Errorf("prompt did not come by stdin: %q", runs[0].Stdin)
		}
		if out := hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "sigo"}); out != "" {
			t.Errorf("the next step came twice: %q", out)
		}
	})

	t.Run("the config roles beat the frontmatter", func(t *testing.T) {
		repo, id, log := lensWorld(t, "ok", "claude-p")
		mustWrite(t, filepath.Join(repo, ".nxy", "config.json"), `{"review":{"engine":"claude-p"},"roles":{"reviewer-quick":{"model":"opus","effort":"low"}}}`)
		if code, out, errb := runCmd(t, "", "review", "lenses", "--feature", id); code != 0 {
			t.Fatalf("lenses: code %d, out %q, err %q", code, out, errb)
		}
		args := strings.Join(fakeRuns(t, log)[0].Args, " ")
		if !strings.Contains(args, "--model opus") || !strings.Contains(args, "--effort low") {
			t.Errorf("config role ignored: %s", args)
		}
	})

	t.Run("invalid JSON retries once, goes to the agent and a repeat runs only the pending", func(t *testing.T) {
		_, id, log := lensWorld(t, "bad", "claude-p")
		code, out, errb := runCmd(t, "", "review", "lenses", "--feature", id)
		if code != 0 || !strings.Contains(out, "lente base: la revisa el agente nxy:reviewer") {
			t.Fatalf("lenses: code %d, out %q, err %q", code, out, errb)
		}
		if n := len(fakeRuns(t, log)); n != 2 {
			t.Fatalf("claude ran %d times, want 2 (one retry)", n)
		}
		runCmd(t, "", "review", "lenses", "--feature", id)
		if n := len(fakeRuns(t, log)); n != 2 {
			t.Errorf("the repeat ran the lens again (%d runs)", n)
		}
	})

	t.Run("no quota names the lens and the step asks the user", func(t *testing.T) {
		_, id, _ := lensWorld(t, "noquota", "claude-p")
		code, out, errb := runCmd(t, "", "review", "lenses", "--feature", id)
		if code != 0 || !strings.Contains(out, "lente base: sin cuota") {
			t.Fatalf("lenses: code %d, out %q, err %q", code, out, errb)
		}
		if !strings.Contains(out, "AskUserQuestion") {
			t.Errorf("the next step does not ask what to do: %q", out)
		}
	})

	t.Run("no claude goes to the agent", func(t *testing.T) {
		_, id, log := lensWorld(t, "ok", "claude-p")
		t.Setenv("PATH", t.TempDir())
		code, out, errb := runCmd(t, "", "review", "lenses", "--feature", id)
		if code != 0 || !strings.Contains(out, "claude no está instalado") || !strings.Contains(out, "nxy:reviewer") {
			t.Fatalf("lenses: code %d, out %q, err %q", code, out, errb)
		}
		if n := len(fakeRuns(t, log)); n != 0 {
			t.Errorf("claude ran %d times", n)
		}
	})

	t.Run("engine agent runs nothing", func(t *testing.T) {
		_, id, log := lensWorld(t, "ok", "")
		code, out, errb := runCmd(t, "", "review", "lenses", "--feature", id)
		if code != 0 || !strings.Contains(out, "no corrí nada") {
			t.Fatalf("lenses: code %d, out %q, err %q", code, out, errb)
		}
		if n := len(fakeRuns(t, log)); n != 0 {
			t.Errorf("claude ran %d times", n)
		}
	})

	t.Run("cancel leaves no child alive", func(t *testing.T) {
		_, id, log := lensWorld(t, "hang", "claude-p")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for {
				if _, err := os.Stat(log + ".pid"); err == nil {
					cancel()
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		}()
		var out, errb bytes.Buffer
		done := make(chan int, 1)
		go func() { done <- reviewLenses(ctx, []string{"--feature", id}, &out, &errb) }()
		select {
		case code := <-done:
			if code == 0 || !strings.Contains(out.String(), "repetí el comando") {
				t.Fatalf("cancel: code %d, out %q, err %q", code, out.String(), errb.String())
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the command did not end after the cancel")
		}
		b, err := os.ReadFile(log + ".pid")
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := strconv.Atoi(string(b))
		deadline := time.Now().Add(10 * time.Second)
		for pidAlive(pid) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if pidAlive(pid) {
			t.Errorf("grandchild %d still alive", pid)
		}
	})
}
