// Package programtest has what the tests of the built programs share: building
// them, running them as a person would, installing the shell and the plugin in a
// folder of their own, and a fake GitHub. Only tests may import it (archtest).
package programtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// HookJSON is the smallest payload of a PreToolUse hook.
const HookJSON = `{"hook_event_name":"PreToolUse","tool_name":"Bash","session_id":"s1","cwd":"."}`

// RepoRoot is the folder of go.mod, above the folder of the package under test.
func RepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("no go.mod above the working folder")
		}
		dir = up
	}
}

// ExeName is the file name of the program base in this system.
func ExeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// goCacheEnv holds the real Go caches, computed before any test changes HOME,
// so builds under a temp HOME do not download read-only modules into it.
var goCacheEnv []string

func init() {
	b, err := exec.Command("go", "env", "GOMODCACHE", "GOCACHE", "GOPATH").Output()
	if err != nil {
		return
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	for i, k := range []string{"GOMODCACHE", "GOCACHE", "GOPATH"} {
		if i < len(lines) && strings.TrimSpace(lines[i]) != "" {
			goCacheEnv = append(goCacheEnv, k+"="+strings.TrimSpace(lines[i]))
		}
	}
}

// GoBuild runs go build in dir, leaving the program in out.
func GoBuild(t *testing.T, dir, out string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", append([]string{"build", "-o", out}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), goCacheEnv...)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
}

// The programs built once for every test of the process.
var (
	builtMu  sync.Mutex
	builtDir string
	built    = map[string]string{}
)

// Cached returns the program of key, which build leaves in out the first time.
// Nobody writes on it: tests copy it. Clean removes them all.
func Cached(t *testing.T, key string, build func(out string)) string {
	t.Helper()
	builtMu.Lock()
	defer builtMu.Unlock()
	if out, ok := built[key]; ok {
		return out
	}
	if builtDir == "" {
		dir, err := os.MkdirTemp("", "programtest")
		if err != nil {
			t.Fatal(err)
		}
		builtDir = dir
	}
	dir, err := os.MkdirTemp(builtDir, "build")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, ExeName("program"))
	build(out)
	built[key] = out
	return out
}

// Clean removes the programs of Cached; TestMain calls it after the tests.
func Clean() {
	if builtDir != "" {
		_ = os.RemoveAll(builtDir)
	}
}

// Main is the TestMain of a package that only runs built programs.
func Main(m *testing.M) {
	code := m.Run()
	Clean()
	os.Exit(code)
}

// BuildSource builds a program of a single file of source.
func BuildSource(t *testing.T, source string) string {
	t.Helper()
	return Cached(t, source, func(out string) {
		src := t.TempDir()
		if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		GoBuild(t, src, out, "main.go")
	})
}

// installedSrc stands in for an installed nxy: it says which copy ran, with what
// arguments and input, and the version the launcher could not start.
const installedSrc = `package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("x")
		return
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(filepath.Clean(exe))
	in, _ := io.ReadAll(os.Stdin)
	fmt.Printf("%s/%s|%s|%s|%s", filepath.Base(filepath.Dir(dir)), filepath.Base(dir), strings.Join(os.Args[1:], ","), in, os.Getenv("NXY_SHELL_FAILED"))
	code, _ := strconv.Atoi(os.Getenv("NXY_FAKE_EXIT"))
	os.Exit(code)
}
`

// BuildInstalled builds the stand-in of an installed nxy.
func BuildInstalled(t *testing.T) string {
	t.Helper()
	return BuildSource(t, installedSrc)
}

// BuildNxy builds the real binary as version v.
func BuildNxy(t *testing.T, v string) string {
	t.Helper()
	return Cached(t, "nxy "+v, func(out string) {
		GoBuild(t, RepoRoot(t), out, "-ldflags", "-X github.com/mananos/nxy.dev/v2/internal/version.Version="+v, "./cmd/nxy")
	})
}

// Shell is a shell that runs a line.
type Shell struct {
	Name string
	Argv []string // program + flags, the line is appended
	PS   bool
}

// Shells are those of this system.
func Shells(t *testing.T) []Shell {
	t.Helper()
	var out []Shell
	for _, n := range []string{"sh", "dash", "bash"} {
		p, err := exec.LookPath(n)
		if err != nil {
			continue
		}
		// On Windows System32\bash.exe is the WSL launcher, not Git Bash.
		if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(p), "system32") {
			continue
		}
		out = append(out, Shell{Name: n, Argv: []string{p, "-c"}})
	}
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("powershell"); err == nil {
			out = append(out, Shell{Name: "powershell", Argv: []string{p, "-NoProfile", "-NonInteractive", "-Command"}, PS: true})
		}
	}
	if len(out) == 0 {
		t.Skip("no shell found")
	}
	return out
}

// Result is how a program ended.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// RunProgram runs argv in dir with stdin, and env over the environment without
// its NXY_ variables.
func RunProgram(t *testing.T, dir string, env map[string]string, stdin string, argv ...string) Result {
	t.Helper()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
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
	r := Result{Stdout: so.String(), Stderr: se.String()}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.Code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%v: %v", argv, err)
	}
	return r
}

// WantRun checks the exit code and the whole output.
func WantRun(t *testing.T, r Result, code int, out string) {
	t.Helper()
	if r.Code != code || r.Stdout != out {
		t.Fatalf("code=%d stdout=%q stderr=%q, want %d %q", r.Code, r.Stdout, r.Stderr, code, out)
	}
}

// Console is a way of typing nxy.
type Console struct {
	Name string
	// Argv runs the launcher of the folder bin with args
	Argv func(bin string, args []string) (dir string, argv []string)
	Sh   bool // it takes paths with slashes, as the plugin shim does
}

// Consoles are those of this system.
func Consoles(t *testing.T) []Console {
	t.Helper()
	var out []Console
	for _, sh := range Shells(t) {
		program := sh.Argv[0]
		if sh.PS {
			out = append(out, Console{Name: sh.Name, Argv: func(bin string, args []string) (string, []string) {
				line := "& '" + filepath.Join(bin, "nxy.cmd") + "'"
				for _, a := range args {
					line += " '" + a + "'"
				}
				return "", append(append([]string{}, sh.Argv...), line+"; exit $LASTEXITCODE")
			}})
			continue
		}
		out = append(out, Console{Name: sh.Name, Sh: true, Argv: func(bin string, args []string) (string, []string) {
			return "", append([]string{program, filepath.ToSlash(filepath.Join(bin, "nxy"))}, args...)
		}})
	}
	if runtime.GOOS == "windows" {
		out = append(out, Console{Name: "cmd", Argv: func(bin string, args []string) (string, []string) {
			return bin, append([]string{"cmd.exe", "/d", "/c", `.\nxy.cmd`}, args...)
		}})
	}
	return out
}

// Run types nxy with args, with the shell installed in the user folder.
func (c Console) Run(t *testing.T, user, stdin string, env map[string]string, args ...string) Result {
	t.Helper()
	all := map[string]string{"NXY_HOME": user}
	if c.Sh {
		all["NXY_HOME"] = filepath.ToSlash(user)
	}
	for k, v := range env {
		all[k] = v
	}
	dir, argv := c.Argv(filepath.Join(user, "shell", "bin"), args)
	return RunProgram(t, dir, all, stdin, argv...)
}

// CopyFile copies from to to, as a program, making its folder.
func CopyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// UserFolder is a user folder whose path a console could cut.
func UserFolder(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "us er & (x)")
}

// InstallShell leaves in user an installed shell: program as each version, the
// first one in use and the second one the previous, and the launchers.
func InstallShell(t *testing.T, user, program string, versions ...string) {
	t.Helper()
	dir := filepath.Join(user, "shell")
	for _, v := range versions {
		CopyFile(t, program, filepath.Join(dir, v, ExeName("nxy")))
	}
	for i := len(versions) - 1; i >= 0; i-- {
		if _, err := update.Choose(dir, "", versions[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := update.Launchers(dir); err != nil {
		t.Fatal(err)
	}
}

// InstallPlugin leaves in user the plugin of version v, with the shim of 2.9.0 or
// the one of the repo pinned to v.
func InstallPlugin(t *testing.T, user, program, v string) {
	t.Helper()
	from := filepath.Join(RepoRoot(t), "testdata", "shim", "nxy-2.9.0.cmd")
	if v != "2.9.0" {
		from = filepath.Join(RepoRoot(t), "bin", "nxy.cmd")
	}
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if v != "2.9.0" {
		b = bytes.ReplaceAll(b, []byte("NXY_VERSION="+version.Version), []byte("NXY_VERSION="+v))
	}
	CopyFile(t, program, filepath.Join(user, "bin", v, ExeName("nxy")))
	if err := os.WriteFile(filepath.Join(user, "bin", "nxy.cmd"), b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// Tree is every file of dir with its content.
func Tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fmt.Fprintf(&b, "%s %x\n", filepath.ToSlash(rel), sha256.Sum256(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// ReleaseDir is a folder with the release the shim downloads, fake as its binary.
func ReleaseDir(t *testing.T, fake string, corrupt bool) (dir, asset string) {
	t.Helper()
	dir = t.TempDir()
	goarch := runtime.GOARCH
	asset = "nxy_" + version.Version + "_" + runtime.GOOS + "_" + goarch
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	b, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, asset), b, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	hexsum := hex.EncodeToString(sum[:])
	if corrupt {
		hexsum = strings.Repeat("0", 64)
	}
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(hexsum+"  "+asset+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, asset
}

// FileURL is the file:// address of dir.
func FileURL(dir string) string {
	d := filepath.ToSlash(dir)
	if !strings.HasPrefix(d, "/") {
		d = "/" + d
	}
	return "file://" + d
}

// GitHub is a fake GitHub: the list of releases, their binary and checksums,
// and what was asked of it.
type GitHub struct {
	Server *httptest.Server
	Asked  []string
}

// Release is one release of the fake; Bad gives it a wrong checksum.
type Release struct {
	V, Notes string
	Bad      bool
}

// FakeGitHub publishes releases whose binary is program.
func FakeGitHub(t *testing.T, program string, releases ...Release) *GitHub {
	t.Helper()
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	g := &GitHub{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.Asked = append(g.Asked, r.URL.Path)
		var listed []map[string]any
		for _, p := range releases {
			asset := "nxy_" + p.V + "_" + runtime.GOOS + "_" + runtime.GOARCH
			if runtime.GOOS == "windows" {
				asset += ".exe"
			}
			switch r.URL.Path {
			case "/" + p.V + "/bin":
				w.Write(content)
				return
			case "/" + p.V + "/sums":
				sum := sha256.Sum256(content)
				if p.Bad {
					sum = sha256.Sum256(nil)
				}
				fmt.Fprintf(w, "%x  %s\n", sum, asset)
				return
			}
			listed = append(listed, map[string]any{
				"tag_name": "v" + p.V, "html_url": "https://example.test/" + p.V, "body": p.Notes,
				"assets": []map[string]string{
					{"name": asset, "browser_download_url": g.Server.URL + "/" + p.V + "/bin"},
					{"name": "checksums.txt", "browser_download_url": g.Server.URL + "/" + p.V + "/sums"},
				},
			})
		}
		_ = json.NewEncoder(w).Encode(listed)
	}))
	t.Cleanup(g.Server.Close)
	return g
}

// DocLines are the lines of docs/shell.md that install the shell.
type DocLines struct{ PS, PSBeta, SH, SHBeta string }

// InstallLines reads them from the docs.
func InstallLines(t *testing.T) DocLines {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(RepoRoot(t), "docs", "shell.md"))
	if err != nil {
		t.Fatal(err)
	}
	var d DocLines
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(line)
		beta := regexp.MustCompile(`\bbeta\b`).MatchString(line)
		switch {
		case strings.HasPrefix(line, "powershell -c ") && strings.Contains(line, "/install/nxy.ps1"):
			if beta {
				d.PSBeta = line
			} else {
				d.PS = line
			}
		case strings.HasPrefix(line, "curl ") && strings.Contains(line, "/install/nxy.sh"):
			if beta {
				d.SHBeta = line
			} else {
				d.SH = line
			}
		}
	}
	if d.PS == "" || d.SH == "" || d.PSBeta == "" || d.SHBeta == "" {
		t.Fatalf("docs/shell.md lacks a line that installs: %+v", d)
	}
	return d
}
