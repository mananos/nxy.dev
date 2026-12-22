package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary re-executes itself as a fake claude: NXY_RUNNER_FAKE picks the
// behaviour and NXY_RUNNER_OUT is where it records what it was given.
func TestMain(m *testing.M) {
	switch os.Getenv("NXY_RUNNER_FAKE") {
	case "":
		os.Exit(m.Run())
	case "sleep":
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	case "busy":
		// says it is up, so its working folder is already held open
		os.Stdout.WriteString(".")
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	}
	fakeClaude(os.Getenv("NXY_RUNNER_FAKE"))
}

type seen struct {
	Args  []string
	Cwd   string
	Files []string
	Stdin string
	Env   map[string]string
}

func fakeClaude(mode string) {
	cwd, _ := os.Getwd()
	files := []string{}
	if ents, err := os.ReadDir(cwd); err == nil {
		for _, e := range ents {
			files = append(files, e.Name())
		}
	}
	var in strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		in.Write(buf[:n])
		if err != nil {
			break
		}
	}
	env := map[string]string{}
	for _, k := range []string{"FORCE_PROMPT_CACHING_5M", "CLAUDE_CODE_DISABLE_AUTO_MEMORY", "ENABLE_PROMPT_CACHING_1H", "CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD", "CLAUDECODE"} {
		env[k] = os.Getenv(k)
	}
	b, _ := json.Marshal(seen{Args: os.Args[1:], Cwd: cwd, Files: files, Stdin: in.String(), Env: env})
	_ = os.WriteFile(os.Getenv("NXY_RUNNER_OUT"), b, 0o644)
	switch mode {
	case "ok":
		os.Stdout.WriteString(`{"type":"result","subtype":"success","is_error":false,"result":"hola","num_turns":3,` +
			`"usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":5,` +
			`"cache_creation_input_tokens":7,"cache_creation":{"ephemeral_5m_input_tokens":7,"ephemeral_1h_input_tokens":0}},` +
			`"modelUsage":{"claude-opus-9":{"inputTokens":10}}}`)
	case "nousage":
		os.Stdout.WriteString(`{"type":"result","is_error":false,"result":"x","num_turns":1}`)
	case "nologin":
		os.Stdout.WriteString(`{"type":"result","is_error":true,"result":"Not logged in · Please run /login"}`)
		os.Exit(1)
	case "noquota":
		os.Stdout.WriteString(`{"type":"result","is_error":true,"result":"Claude AI usage limit reached|1700000000"}`)
		os.Exit(1)
	case "other":
		os.Stderr.WriteString("boom")
		os.Exit(3)
	case "hang":
		gc := exec.Command(os.Args[0])
		gc.Env = append(os.Environ(), "NXY_RUNNER_FAKE=sleep")
		if err := gc.Start(); err != nil {
			os.Exit(2)
		}
		_ = os.WriteFile(os.Getenv("NXY_RUNNER_OUT")+".pid", []byte(strconv.Itoa(gc.Process.Pid)), 0o644)
		time.Sleep(5 * time.Minute)
	}
	os.Exit(0)
}

func setup(t *testing.T, mode string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "seen.json")
	t.Setenv("NXY_RUNNER_FAKE", mode)
	t.Setenv("NXY_RUNNER_OUT", out)
	t.Setenv("ENABLE_PROMPT_CACHING_1H", "1")
	t.Setenv("CLAUDECODE", "1")
	old := lookPath
	lookPath = func(string) (string, error) { return os.Args[0], nil }
	t.Cleanup(func() { lookPath = old })
	return out
}

func readSeen(t *testing.T, out string) seen {
	t.Helper()
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var s seen
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func kindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return -1
}

func pidAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer p.Release()
	if runtime.GOOS == "windows" {
		return true
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func TestClaudeRun(t *testing.T) {
	repo1, repo2 := t.TempDir(), t.TempDir()
	req := Request{
		Prompt: "revisá esto", System: "sos reviewer", Model: "opus", Effort: "high",
		Repos: []string{repo1, repo2}, Timeout: 20 * time.Second,
	}

	t.Run("arguments, cwd, stdin, env and result", func(t *testing.T) {
		out := setup(t, "ok")
		res, err := Run(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		s := readSeen(t, out)
		if s.Stdin != req.Prompt {
			t.Errorf("stdin = %q", s.Stdin)
		}
		for _, want := range []string{"--print", "--restricted", "--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence"} {
			if !slices.Contains(s.Args, want) {
				t.Errorf("missing %s in %v", want, s.Args)
			}
		}
		arg := func(flag string) string {
			for i, a := range s.Args {
				if a == flag && i+1 < len(s.Args) {
					return s.Args[i+1]
				}
				if v, ok := strings.CutPrefix(a, flag+"="); ok {
					return v
				}
			}
			return "<absent>"
		}
		if v := arg("--tools"); v != "Read,Grep,Glob" {
			t.Errorf("--tools = %q", v)
		}
		if v := arg("--permission-mode"); v != "dontAsk" {
			t.Errorf("--permission-mode = %q", v)
		}
		if v := arg("--setting-sources"); v != "" {
			t.Errorf("--setting-sources = %q, want empty", v)
		}
		if v := arg("--output-format"); v != "json" {
			t.Errorf("--output-format = %q", v)
		}
		if arg("--model") != "opus" || arg("--effort") != "high" || arg("--system-prompt") != "sos reviewer" {
			t.Errorf("model/effort/system wrong: %v", s.Args)
		}
		i := slices.Index(s.Args, "--add-dir")
		if i < 0 || !slices.Contains(s.Args[i:], repo1) || !slices.Contains(s.Args[i:], repo2) {
			t.Errorf("--add-dir repos missing: %v", s.Args)
		}
		for _, a := range s.Args {
			if strings.Contains(a, req.Prompt) {
				t.Errorf("prompt leaked into argv: %v", s.Args)
			}
		}
		if s.Env["FORCE_PROMPT_CACHING_5M"] != "1" || s.Env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] != "1" {
			t.Errorf("env = %v", s.Env)
		}
		if s.Env["ENABLE_PROMPT_CACHING_1H"] != "" || s.Env["CLAUDECODE"] != "" || s.Env["CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD"] != "" {
			t.Errorf("inherited vars not dropped: %v", s.Env)
		}
		if _, err := os.Stat(s.Cwd); !os.IsNotExist(err) {
			t.Errorf("temp cwd %s still exists (err %v)", s.Cwd, err)
		}
		if res.Text != "hola" || res.Model != "claude-opus-9" || res.Turns != 3 || !res.UsageKnown {
			t.Errorf("result = %+v", res)
		}
		u := res.Usage
		if u.Input != 10 || u.Output != 20 || u.CacheRead != 5 || u.CacheWrite5m != 7 || u.CacheWrite1h != 0 {
			t.Errorf("usage = %+v", u)
		}
	})

	t.Run("cwd was empty", func(t *testing.T) {
		out := setup(t, "ok")
		// the fake records cwd before anything else; emptiness is checked via the listing it would see
		if _, err := Run(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		s := readSeen(t, out)
		if s.Cwd == repo1 || s.Cwd == repo2 || s.Cwd == "" {
			t.Errorf("cwd = %q", s.Cwd)
		}
		if s.Files == nil || len(s.Files) != 0 {
			t.Errorf("cwd entries = %v, want an empty list", s.Files)
		}
	})

	t.Run("usage absent is unknown", func(t *testing.T) {
		setup(t, "nousage")
		res, err := Run(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if res.UsageKnown {
			t.Errorf("usage should be unknown: %+v", res)
		}
	})

	t.Run("failure kinds", func(t *testing.T) {
		for mode, want := range map[string]Kind{"nologin": NoLogin, "noquota": NoQuota, "other": Other} {
			setup(t, mode)
			_, err := Run(context.Background(), req)
			if kindOf(err) != want {
				t.Errorf("%s: kind = %v (%v), want %v", mode, kindOf(err), err, want)
			}
		}
	})

	t.Run("no claude", func(t *testing.T) {
		setup(t, "ok")
		lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
		_, err := Run(context.Background(), req)
		if kindOf(err) != NoClaude {
			t.Errorf("kind = %v (%v)", kindOf(err), err)
		}
	})

	for name, tc := range map[string]struct {
		want   Kind
		cancel bool
	}{"timeout": {Timeout, false}, "canceled": {Canceled, true}} {
		t.Run(name+" leaves no child alive", func(t *testing.T) {
			out := setup(t, "hang")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := req
			r.Timeout = 20 * time.Second
			if tc.cancel {
				go func() {
					for {
						if _, err := os.Stat(out + ".pid"); err == nil {
							cancel()
							return
						}
						time.Sleep(20 * time.Millisecond)
					}
				}()
			} else {
				r.Timeout = 1500 * time.Millisecond
			}
			_, err := Run(ctx, r)
			if kindOf(err) != tc.want {
				t.Fatalf("kind = %v (%v), want %v", kindOf(err), err, tc.want)
			}
			s := readSeen(t, out)
			if _, err := os.Stat(s.Cwd); !os.IsNotExist(err) {
				t.Errorf("temp cwd still exists")
			}
			b, err := os.ReadFile(out + ".pid")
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
}

func TestRemoveTempWaitsForBusyFolder(t *testing.T) {
	dir, err := os.MkdirTemp("", "nxy-claude-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	child := exec.Command(os.Args[0])
	child.Dir = dir
	child.Env = append(os.Environ(), "NXY_RUNNER_FAKE=busy")
	up, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})
	if _, err := up.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	kill := time.AfterFunc(300*time.Millisecond, func() { _ = child.Process.Kill() })
	defer kill.Stop()

	removeTemp(dir)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("temp folder %s still exists (err %v)", dir, err)
	}
}
