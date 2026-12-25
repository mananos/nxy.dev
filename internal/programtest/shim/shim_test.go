// Package shim tests the shim of the plugin, bin/nxy.cmd, running it in the
// shells of the system.
package shim

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/programtest"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

const (
	hookLine = `. "%s"; exit $LASTEXITCODE`
	hookJSON = programtest.HookJSON
)

type (
	shellSpec = programtest.Shell
	result    = programtest.Result
)

var (
	repoRoot   = programtest.RepoRoot
	exeName    = programtest.ExeName
	goBuild    = programtest.GoBuild
	shells     = programtest.Shells
	copyFile   = programtest.CopyFile
	releaseDir = programtest.ReleaseDir
	fileURL    = programtest.FileURL
)

func TestMain(m *testing.M) { programtest.Main(m) }

// fakeSrc stands in for the nxy binary: it records its args and stdin in $NXY_MARK
// and exits with $NXY_FAKE_EXIT (default 0). It proves what the shim ran and that stdin got through.
const fakeSrc = `package main

import (
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	in, _ := io.ReadAll(os.Stdin)
	if m := os.Getenv("NXY_MARK"); m != "" {
		os.WriteFile(m, []byte(strings.Join(os.Args[1:], " ")+"\n"+string(in)), 0o644)
	}
	code, _ := strconv.Atoi(os.Getenv("NXY_FAKE_EXIT"))
	os.Exit(code)
}
`

// isDash reports whether sh is dash, whose `.` takes no arguments.
func isDash(sh shellSpec) bool {
	if sh.Name == "dash" {
		return true
	}
	if sh.PS || len(sh.Argv) == 0 || runtime.GOOS == "windows" {
		return false
	}
	p, err := filepath.EvalSymlinks(sh.Argv[0])
	return err == nil && strings.HasPrefix(filepath.Base(p), "dash")
}

func buildFake(t *testing.T) string {
	t.Helper()
	return programtest.BuildSource(t, fakeSrc)
}

// postJSON is a realistic PostToolUse payload; tool_input carries a later "hook_event_name":"Stop"
// to prove the first occurrence wins.
const postJSON = `{"session_id":"s1","transcript_path":"t.jsonl","cwd":".","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"echo \"hook_event_name\":\"Stop\""}}`

// runShim runs the exact hook line under sh with a PreToolUse payload on stdin.
func runShim(t *testing.T, sh shellSpec, env map[string]string) result {
	t.Helper()
	return runShimIn(t, sh, env, hookJSON)
}

func runShimIn(t *testing.T, sh shellSpec, env map[string]string, stdin string) result {
	t.Helper()
	return runShimLine(t, sh, env, stdin, hookLine)
}

// runShimLine runs format (a %s for the shim path) under sh.
func runShimLine(t *testing.T, sh shellSpec, env map[string]string, stdin, format string) result {
	t.Helper()
	shim := filepath.Join(repoRoot(t), "bin", "nxy.cmd")
	if !sh.PS {
		shim = filepath.ToSlash(shim)
	}
	line := strings.Replace(format, "%s", shim, 1)
	cmd := exec.Command(sh.Argv[0], append(append([]string{}, sh.Argv[1:]...), line)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "NXY_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = strings.NewReader(stdin)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	r := result{Stdout: so.String(), Stderr: se.String()}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.Code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%s: %v", sh.Name, err)
	}
	return r
}

func home(sh shellSpec, dir string) string {
	if sh.PS {
		return filepath.FromSlash(dir)
	}
	return filepath.ToSlash(dir)
}

func assertMark(t *testing.T, mark string) {
	t.Helper()
	b, err := os.ReadFile(mark)
	if err != nil {
		t.Fatalf("binary did not run (no mark): %v", err)
	}
	s := string(b)
	if !strings.HasPrefix(s, "hook\n") || !strings.Contains(s, `"hook_event_name":"PreToolUse"`) {
		t.Fatalf("binary ran without the hook arg or stdin: %q", s)
	}
}

// assertWarned checks the visible failure: exit 0 and a valid systemMessage JSON on stdout.
func assertWarned(t *testing.T, r result, want string) {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
	}
	var m struct {
		SystemMessage string `json:"systemMessage"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &m); err != nil {
		t.Fatalf("stdout is not valid JSON: %v (%q)", err, r.Stdout)
	}
	if !strings.HasPrefix(m.SystemMessage, "nxy: ") || !strings.Contains(m.SystemMessage, want) {
		t.Fatalf("systemMessage %q lacks %q", m.SystemMessage, want)
	}
}

// assertTold checks the model-facing text: hookSpecificOutput for the event, with the reason in it.
func assertTold(t *testing.T, r result, event, reason string) {
	t.Helper()
	var m struct {
		HSO struct {
			Event   string `json:"hookEventName"`
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Stdout)), &m); err != nil {
		t.Fatalf("stdout is not valid JSON: %v (%q)", err, r.Stdout)
	}
	if m.HSO.Event != event {
		t.Fatalf("hookEventName=%q want %q (stdout %q)", m.HSO.Event, event, r.Stdout)
	}
	if !strings.Contains(m.HSO.Context, "nxy no está corriendo") || !strings.Contains(m.HSO.Context, reason) {
		t.Fatalf("additionalContext %q lacks the notice or %q", m.HSO.Context, reason)
	}
}

// assertAntivirus checks the Windows-only quarantine hint in the systemMessage.
func assertAntivirus(t *testing.T, r result) {
	t.Helper()
	has := strings.Contains(r.Stdout, "antivirus")
	if has != (runtime.GOOS == "windows") {
		t.Fatalf("antivirus hint present=%v on %s: %q", has, runtime.GOOS, r.Stdout)
	}
}

func assertNotTold(t *testing.T, r result) {
	t.Helper()
	if strings.Contains(r.Stdout, "hookSpecificOutput") {
		t.Fatalf("model text on an event that must get systemMessage only: %q", r.Stdout)
	}
}

// checkEvents runs the failing shim over the payload table: events the model is told about, and
// payloads that must degrade to the systemMessage only (valid JSON, no hookSpecificOutput).
func checkEvents(t *testing.T, sh shellSpec, env map[string]string, reason string) {
	t.Helper()
	for _, ev := range []string{"SessionStart", "UserPromptSubmit"} {
		r := runShimIn(t, sh, env, `{"session_id":"s1","cwd":".","hook_event_name":"`+ev+`","prompt":"hi"}`)
		assertWarned(t, r, reason)
		assertTold(t, r, ev, reason)
	}
	for _, in := range []string{
		"",
		`{"session_id":"s1","hook_event_name":"Stop"}`,
		"not json at all",
	} {
		r := runShimIn(t, sh, env, in)
		assertWarned(t, r, reason)
		assertNotTold(t, r)
	}
	// Spaced JSON: the sh half still parses it, the batch half falls back; either way valid JSON.
	r := runShimIn(t, sh, env, `{ "session_id": "s1", "hook_event_name": "PostToolUse" }`)
	assertWarned(t, r, reason)
}

func TestShimMissingBinaryTellsModel(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			env := map[string]string{"NXY_HOME": home(sh, h), "NXY_BIN": home(sh, filepath.Join(h, "missing"))}
			r := runShimIn(t, sh, env, postJSON)
			assertWarned(t, r, "binary not found")
			assertTold(t, r, "PostToolUse", "binary not found")
			assertAntivirus(t, r)
			r = runShim(t, sh, env)
			assertWarned(t, r, "binary not found")
			assertNotTold(t, r)
			checkEvents(t, sh, env, "binary not found")
			// Metacharacters in the path must round-trip into valid JSON.
			odd := "a&b)c!d"
			env["NXY_BIN"] = home(sh, filepath.Join(h, odd, "missing"))
			r = runShimIn(t, sh, env, postJSON)
			assertWarned(t, r, odd)
			assertTold(t, r, "PostToolUse", odd)
		})
	}
}

func TestShimUnrunnableBinaryTellsModel(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			bad := filepath.Join(h, exeName("bad"))
			if err := os.WriteFile(bad, []byte("this is not an executable\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{"NXY_HOME": home(sh, h), "NXY_BIN": home(sh, bad)}
			r := runShimIn(t, sh, env, postJSON)
			assertWarned(t, r, "could not run")
			assertTold(t, r, "PostToolUse", "could not run")
			assertAntivirus(t, r)
			r = runShim(t, sh, env)
			assertWarned(t, r, "could not run")
			assertNotTold(t, r)
			checkEvents(t, sh, env, "could not run")
			odd := filepath.Join(h, "a&b)c!d")
			if err := os.MkdirAll(odd, 0o755); err != nil {
				t.Fatal(err)
			}
			bad2 := filepath.Join(odd, exeName("bad"))
			if err := os.WriteFile(bad2, []byte("this is not an executable\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			env["NXY_BIN"] = home(sh, bad2)
			r = runShimIn(t, sh, env, postJSON)
			assertWarned(t, r, "a&b)c!d")
			assertTold(t, r, "PostToolUse", "a&b)c!d")
		})
	}
}

func TestShimMissingBinaryWarns(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_BIN": home(sh, filepath.Join(h, "missing"))})
			assertWarned(t, r, "binary not found")
			if !strings.Contains(r.Stderr, "nxy:") {
				t.Fatalf("stderr line missing: %q", r.Stderr)
			}
		})
	}
}

func TestShimUnrunnableBinaryWarns(t *testing.T) {
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			bad := filepath.Join(h, exeName("bad"))
			if err := os.WriteFile(bad, []byte("this is not an executable\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_BIN": home(sh, bad)})
			assertWarned(t, r, "could not run")
		})
	}
}

func TestShimInstalledBinary(t *testing.T) {
	fake := buildFake(t)
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			mark := filepath.Join(t.TempDir(), "mark")
			copyFile(t, fake, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_MARK": mark})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			assertMark(t, mark)
		})
	}
}

// With arguments the shim runs that command (slash commands, statusline): args and stdin get through,
// the exit code comes back, and a missing binary is a plain stderr line with exit 1 (no hook JSON).
func TestShimCommandArgs(t *testing.T) {
	fake := buildFake(t)
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			if isDash(sh) {
				// dash's `.` takes no arguments: slash commands run in bash/zsh/PowerShell, and the
				// statusline line on Linux runs the shim as a script (TestShimAsScript covers dash).
				t.Skip("dash does not pass arguments to a sourced file")
			}
			h := t.TempDir()
			mark := filepath.Join(t.TempDir(), "mark")
			copyFile(t, fake, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			env := map[string]string{"NXY_HOME": home(sh, h), "NXY_MARK": mark, "NXY_FAKE_EXIT": "3"}
			r := runShimLine(t, sh, env, "payload", `. "%s" locate "where is x"; exit $LASTEXITCODE`)
			if r.Code != 3 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			b, err := os.ReadFile(mark)
			if err != nil {
				t.Fatalf("binary did not run: %v", err)
			}
			if string(b) != "locate where is x\npayload" {
				t.Fatalf("mark = %q", b)
			}
			r = runShimLine(t, sh, map[string]string{"NXY_HOME": home(sh, t.TempDir()), "NXY_RELEASE_URL": "file:///nonexistent"},
				"", `. "%s" stats; exit $LASTEXITCODE`)
			if r.Code != 1 || strings.Contains(r.Stdout, "systemMessage") || !strings.Contains(r.Stderr, "nxy: ") {
				t.Fatalf("missing binary: code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
		})
	}
}

// The statusline on Linux/macOS runs the shim as a script (`sh <shim> statusline`), not sourced.
func TestShimAsScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the statusline line on Windows sources the shim")
	}
	fake := buildFake(t)
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			mark := filepath.Join(t.TempDir(), "mark")
			copyFile(t, fake, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			line := sh.Argv[0] + ` "%s" statusline`
			r := runShimLine(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_MARK": mark}, "{}", line)
			if r.Code != 0 {
				t.Fatalf("code=%d stderr=%q", r.Code, r.Stderr)
			}
			if b, _ := os.ReadFile(mark); string(b) != "statusline\n{}" {
				t.Fatalf("mark = %q", b)
			}
		})
	}
}

// A ! in the install path must survive the batch half (delayed expansion would eat it).
func TestShimBangInPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("batch half only")
	}
	fake := buildFake(t)
	for _, sh := range shells(t) {
		if !sh.PS {
			continue
		}
		t.Run(sh.Name, func(t *testing.T) {
			h := filepath.Join(t.TempDir(), "hi!there")
			mark := filepath.Join(t.TempDir(), "mark")
			copyFile(t, fake, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_MARK": mark})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			assertMark(t, mark)
		})
	}
}

func TestShimExitCode(t *testing.T) {
	fake := buildFake(t)
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			copyFile(t, fake, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_FAKE_EXIT": "2"})
			if r.Code != 2 {
				t.Fatalf("code=%d want 2 stderr=%q", r.Code, r.Stderr)
			}
		})
	}
}

func TestShimRealBinary(t *testing.T) {
	real := filepath.Join(t.TempDir(), exeName("nxy"))
	goBuild(t, repoRoot(t), real, "./cmd/nxy")
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			copyFile(t, real, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h)})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
		})
	}
}

func TestShimNXYBinWins(t *testing.T) {
	fake := buildFake(t)
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			h := t.TempDir()
			// A binary in bin/<version>/ that the override must beat.
			copyFile(t, fake, filepath.Join(h, "bin", version.Version, exeName("nxy")))
			override := filepath.Join(t.TempDir(), exeName("other"))
			copyFile(t, fake, override)
			mark := filepath.Join(t.TempDir(), "mark")
			r := runShim(t, sh, map[string]string{
				"NXY_HOME": home(sh, h), "NXY_BIN": home(sh, override), "NXY_MARK": mark,
			})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			assertMark(t, mark)
			// With NXY_BIN pointing nowhere, the versioned binary must NOT be used.
			r = runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_BIN": home(sh, filepath.Join(h, "missing")), "NXY_MARK": mark + "2"})
			assertWarned(t, r, "binary not found")
			if _, err := os.Stat(mark + "2"); err == nil {
				t.Fatal("versioned binary ran although NXY_BIN was set")
			}
			if !strings.Contains(r.Stderr, "nxy:") {
				t.Fatalf("expected one nxy: line on stderr, got %q", r.Stderr)
			}
		})
	}
}

func TestShimDownload(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			rel, _ := releaseDir(t, fake, false)
			h := t.TempDir()
			mark := filepath.Join(t.TempDir(), "mark")
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": fileURL(rel), "NXY_MARK": mark})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			if _, err := os.Stat(filepath.Join(h, "bin", version.Version, exeName("nxy"))); err != nil {
				t.Fatalf("not installed: %v (stderr %q)", err, r.Stderr)
			}
			assertMark(t, mark)
			left, _ := filepath.Glob(filepath.Join(h, "bin", version.Version, "*"))
			if len(left) != 1 {
				t.Fatalf("leftovers in bin dir: %v", left)
			}
		})
	}
}

func TestShimBadChecksum(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			rel, _ := releaseDir(t, fake, true)
			h := t.TempDir()
			mark := filepath.Join(t.TempDir(), "mark")
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": fileURL(rel), "NXY_MARK": mark})
			assertWarned(t, r, "checksum")
			if !strings.Contains(r.Stderr, "checksum") {
				t.Fatalf("stderr does not name the checksum: %q", r.Stderr)
			}
			if _, err := os.Stat(filepath.Join(h, "bin", version.Version, exeName("nxy"))); err == nil {
				t.Fatal("binary installed despite a bad checksum")
			}
			if _, err := os.Stat(mark); err == nil {
				t.Fatal("binary ran despite a bad checksum")
			}
		})
	}
}

func TestShimConcurrentDownload(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			rel, asset := releaseDir(t, fake, false)
			var hits int32
			start := time.Now()
			ms := func() int64 { return time.Since(start).Milliseconds() }
			var logMu sync.Mutex
			var reqLog []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				logMu.Lock()
				reqLog = append(reqLog, fmt.Sprintf("+%dms %s %s from %s ua=%q", ms(), r.Method, r.URL.Path, r.RemoteAddr, r.Header.Get("User-Agent")))
				logMu.Unlock()
				if strings.HasSuffix(r.URL.Path, "/"+asset) {
					atomic.AddInt32(&hits, 1)
					time.Sleep(2 * time.Second) // a slow download, so the others overlap it
				}
				http.FileServer(http.Dir(rel)).ServeHTTP(w, r)
			}))
			defer srv.Close()
			h := t.TempDir()
			env := map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": srv.URL}
			const n = 4
			res := make([]result, n)
			var t0, t1 [n]int64
			var wg sync.WaitGroup
			for i := 0; i < n; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					t0[i] = ms()
					res[i] = runShim(t, sh, env)
					t1[i] = ms()
				}(i)
			}
			wg.Wait()
			for i, r := range res {
				// The runs that lose the race skip with a visible warning; the winner is silent.
				if r.Stdout != "" {
					assertWarned(t, r, "in another hook")
					if strings.Contains(r.Stdout, "until this is fixed") {
						t.Fatalf("transient lock reported as broken: %q", r.Stdout)
					}
				} else if r.Code != 0 {
					t.Fatalf("hook %d: code=%d stderr=%q", i, r.Code, r.Stderr)
				}
			}
			if got := atomic.LoadInt32(&hits); got != 1 {
				var b strings.Builder
				logMu.Lock()
				b.WriteString("requests:\n")
				for _, l := range reqLog {
					b.WriteString("  " + l + "\n")
				}
				logMu.Unlock()
				b.WriteString("runs:\n")
				for i, r := range res {
					fmt.Fprintf(&b, "  run %d: %d..%dms code=%d stdout=%q stderr=%q\n", i, t0[i], t1[i], r.Code, r.Stdout, r.Stderr)
				}
				dir := filepath.Join(h, "bin", version.Version)
				b.WriteString("bin dir " + dir + ":\n")
				ents, err := os.ReadDir(dir)
				if err != nil {
					fmt.Fprintf(&b, "  readdir: %v\n", err)
				}
				for _, e := range ents {
					var size int64 = -1
					if fi, err := e.Info(); err == nil {
						size = fi.Size()
					}
					fmt.Fprintf(&b, "  %s size=%d dir=%v\n", e.Name(), size, e.IsDir())
				}
				t.Fatalf("binary fetched %d times, want 1\n%s", got, b.String())
			}
			if _, err := os.Stat(filepath.Join(h, "bin", version.Version, exeName("nxy"))); err != nil {
				t.Fatalf("not installed: %v", err)
			}
			left, _ := filepath.Glob(filepath.Join(h, "bin", version.Version, "*"))
			if len(left) != 1 {
				t.Fatalf("leftovers in bin dir: %v", left)
			}
		})
	}
}

func TestShimStaleCleanup(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			rel, _ := releaseDir(t, fake, false)
			h := t.TempDir()
			dir := filepath.Join(h, "bin", version.Version)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-72 * time.Hour)
			stale := []string{filepath.Join(dir, exeName("nxy")+".111.tmp"), filepath.Join(dir, exeName("nxy")+".111.sums")}
			for _, p := range stale {
				if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(p, old, old); err != nil {
					t.Fatal(err)
				}
			}
			lock := filepath.Join(dir, exeName("nxy")+".lock")
			if err := os.Mkdir(lock, 0o755); err != nil { // a lock DIRECTORY, as the previous shim left it
				t.Fatal(err)
			}
			dead := time.Now().Add(-10 * time.Minute)
			if err := os.Chtimes(lock, dead, dead); err != nil {
				t.Fatal(err)
			}
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": fileURL(rel)})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			left, _ := filepath.Glob(filepath.Join(dir, "*"))
			if len(left) != 1 || filepath.Base(left[0]) != exeName("nxy") {
				t.Fatalf("stale files not cleaned, left: %v (stderr %q)", left, r.Stderr)
			}
		})
	}
}

func TestShimPrunesOldVersions(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	var maj, min, pat int
	if _, err := fmt.Sscanf(version.Version, "%d.%d.%d", &maj, &min, &pat); err != nil {
		t.Fatalf("version %q: %v", version.Version, err)
	}
	lower := []string{"0.0.1", fmt.Sprintf("%d.99.99", maj-1)}
	if min > 0 {
		lower = append(lower, fmt.Sprintf("%d.%d.9", maj, min-1))
	}
	if pat > 0 {
		lower = append(lower, fmt.Sprintf("%d.%d.%d", maj, min, pat-1))
	}
	// Numerically greater but lexically smaller than the current one.
	keep := []string{version.Version, fmt.Sprintf("%d.0.0", maj+10), fmt.Sprintf("%d.%d.0", maj, min+10), fmt.Sprintf("%d.%d.%d", maj, min, pat+1), "dev"}
	setup := func(t *testing.T, h string) {
		for _, v := range append(append([]string{}, lower...), keep...) {
			d := filepath.Join(h, "bin", v)
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "f"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(h, "bin", "nxy.cmd"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(h, "run", "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h, "run", "sub", "f"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			rel, _ := releaseDir(t, fake, false)
			h := t.TempDir()
			setup(t, h)
			if err := os.Remove(filepath.Join(h, "bin", version.Version, "f")); err != nil {
				t.Fatal(err)
			}
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": fileURL(rel)})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			for _, v := range lower {
				if exists(filepath.Join(h, "bin", v)) {
					t.Errorf("old version %s not deleted", v)
				}
			}
			for _, v := range keep {
				if !exists(filepath.Join(h, "bin", v)) {
					t.Errorf("version %s was deleted", v)
				}
			}
			if !exists(filepath.Join(h, "bin", "nxy.cmd")) {
				t.Error("bin/nxy.cmd was deleted")
			}
			if exists(filepath.Join(h, "run")) {
				t.Error("run/ not deleted")
			}

			// No download (binary already there): nothing is touched.
			h2 := t.TempDir()
			setup(t, h2)
			b, err := os.ReadFile(fake)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(h2, "bin", version.Version, exeName("nxy")), b, 0o755); err != nil {
				t.Fatal(err)
			}
			r = runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h2), "NXY_RELEASE_URL": fileURL(rel)})
			if r.Code != 0 || r.Stdout != "" {
				t.Fatalf("no-download: code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			for _, v := range lower {
				if !exists(filepath.Join(h2, "bin", v)) {
					t.Errorf("no-download: %s deleted", v)
				}
			}
			if !exists(filepath.Join(h2, "run", "sub", "f")) {
				t.Error("no-download: run/ deleted")
			}
		})
	}
}

func TestShimFreshLockSkips(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	for _, sh := range shells(t) {
		t.Run(sh.Name, func(t *testing.T) {
			rel, _ := releaseDir(t, fake, false)
			h := t.TempDir()
			dir := filepath.Join(h, "bin", version.Version)
			lock := filepath.Join(dir, exeName("nxy")+".lock")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(lock, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			mark := filepath.Join(t.TempDir(), "mark")
			r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": fileURL(rel), "NXY_MARK": mark})
			assertWarned(t, r, "in another hook")
			if !strings.Contains(r.Stderr, "nxy:") {
				t.Fatalf("stderr line missing: %q", r.Stderr)
			}
			if _, err := os.Stat(filepath.Join(dir, exeName("nxy"))); err == nil {
				t.Fatal("downloaded despite a fresh lock")
			}
			if _, err := os.Stat(lock); err != nil {
				t.Fatal("the lock of another run was removed")
			}
			if _, err := os.Stat(mark); err == nil {
				t.Fatal("binary ran without being installed")
			}
		})
	}
}

func TestShimTimeouts(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "bin", "nxy.cmd"))
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct{ half, marker, want string }{
		{"batch binary", `-o "%NXY_TMP%"`, "--max-time 60 "},
		{"batch checksums", `-o "%NXY_SUMS%"`, "--max-time 10 "},
		{"sh binary", `-o "$tmp"`, "--max-time 60 "},
		{"sh checksums", `-o "$sums"`, "--max-time 10 "},
	}
	for _, c := range checks {
		found := false
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "curl -fsSL") && strings.Contains(line, c.marker) {
				found = true
				if !strings.Contains(line, c.want) {
					t.Errorf("%s: want %q in %q", c.half, c.want, line)
				}
			}
		}
		if !found {
			t.Errorf("%s: curl line not found", c.half)
		}
	}
}

func TestShimLockAge(t *testing.T) {
	fake := buildFake(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	for _, sh := range shells(t) {
		for _, tc := range []struct {
			name string
			age  time.Duration
			kept bool
		}{{"90s kept", 90 * time.Second, true}, {"3min removed", 3 * time.Minute, false}} {
			t.Run(sh.Name+"/"+tc.name, func(t *testing.T) {
				rel, _ := releaseDir(t, fake, false)
				h := t.TempDir()
				dir := filepath.Join(h, "bin", version.Version)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				lock := filepath.Join(dir, exeName("nxy")+".lock")
				if err := os.WriteFile(lock, nil, 0o644); err != nil {
					t.Fatal(err)
				}
				when := time.Now().Add(-tc.age)
				if err := os.Chtimes(lock, when, when); err != nil {
					t.Fatal(err)
				}
				r := runShim(t, sh, map[string]string{"NXY_HOME": home(sh, h), "NXY_RELEASE_URL": fileURL(rel)})
				_, err := os.Stat(filepath.Join(dir, exeName("nxy")))
				if tc.kept {
					assertWarned(t, r, "in another hook")
					if err == nil {
						t.Fatal("downloaded despite a lock younger than 2 minutes")
					}
					if _, err := os.Stat(lock); err != nil {
						t.Fatal("the lock was removed")
					}
				} else if err != nil {
					t.Fatalf("lock older than 2 minutes not cleared: %q %q", r.Stdout, r.Stderr)
				}
			})
		}
	}
}

func TestShimVersion(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "bin", "nxy.cmd"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^(?:set "NXY_VERSION=([^"]+)"|NXY_VERSION=(\S+))$`)
	m := re.FindAllStringSubmatch(string(b), -1)
	if len(m) != 2 {
		t.Fatalf("want 2 pinned lines (batch + sh), got %d", len(m))
	}
	for _, x := range m {
		if got := x[1] + x[2]; got != version.Version {
			t.Fatalf("shim pins %q, version.Version is %q", got, version.Version)
		}
	}
}
