package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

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

const newPlugin = "9.0.0"

func buildInstalled(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "installed.go"), []byte(installedSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), exeName("installed"))
	goBuild(t, src, out, "installed.go")
	return out
}

// buildNxy builds the real binary as version v.
func buildNxy(t *testing.T, v string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), exeName("nxy"))
	goBuild(t, repoRoot(t), out, "-ldflags", "-X github.com/mananos/nxy.dev/v2/internal/version.Version="+v, "./cmd/nxy")
	return out
}

// console is a way of typing nxy.
type console struct {
	name string
	// argv runs the launcher of the folder bin with args
	argv func(bin string, args []string) (dir string, argv []string)
	sh   bool // it takes paths with slashes, as the plugin shim does
}

func consoles(t *testing.T) []console {
	t.Helper()
	var out []console
	for _, sh := range shells(t) {
		program := sh.argv[0]
		if sh.ps {
			out = append(out, console{name: sh.name, argv: func(bin string, args []string) (string, []string) {
				line := "& '" + filepath.Join(bin, "nxy.cmd") + "'"
				for _, a := range args {
					line += " '" + a + "'"
				}
				return "", append(append([]string{}, sh.argv...), line+"; exit $LASTEXITCODE")
			}})
			continue
		}
		out = append(out, console{name: sh.name, sh: true, argv: func(bin string, args []string) (string, []string) {
			return "", append([]string{program, filepath.ToSlash(filepath.Join(bin, "nxy"))}, args...)
		}})
	}
	if runtime.GOOS == "windows" {
		out = append(out, console{name: "cmd", argv: func(bin string, args []string) (string, []string) {
			return bin, append([]string{"cmd.exe", "/d", "/c", `.\nxy.cmd`}, args...)
		}})
	}
	return out
}

func runProgram(t *testing.T, dir string, env map[string]string, stdin string, argv ...string) result {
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
	r := result{stdout: so.String(), stderr: se.String()}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%v: %v", argv, err)
	}
	return r
}

func (c console) run(t *testing.T, user, stdin string, env map[string]string, args ...string) result {
	t.Helper()
	all := map[string]string{"NXY_HOME": user}
	if c.sh {
		all["NXY_HOME"] = filepath.ToSlash(user)
	}
	for k, v := range env {
		all[k] = v
	}
	dir, argv := c.argv(filepath.Join(user, "shell", "bin"), args)
	return runProgram(t, dir, all, stdin, argv...)
}

// userFolder is a user folder whose path a console could cut.
func userFolder(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "us er & (x)")
}

// installShell leaves in user an installed shell: program as each version, the
// first one in use and the second one the previous, and the launchers.
func installShell(t *testing.T, user, program string, versions ...string) {
	t.Helper()
	dir := filepath.Join(user, "shell")
	for _, v := range versions {
		copyFile(t, program, filepath.Join(dir, v, exeName("nxy")))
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

// installPlugin leaves in user the plugin of version v, with the shim of 2.9.0 or
// the one of the repo pinned to v.
func installPlugin(t *testing.T, user, program, v string) {
	t.Helper()
	from := filepath.Join(repoRoot(t), "testdata", "shim", "nxy-2.9.0.cmd")
	if v != "2.9.0" {
		from = filepath.Join(repoRoot(t), "bin", "nxy.cmd")
	}
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if v != "2.9.0" {
		b = bytes.ReplaceAll(b, []byte("NXY_VERSION="+version.Version), []byte("NXY_VERSION="+v))
	}
	copyFile(t, program, filepath.Join(user, "bin", v, exeName("nxy")))
	if err := os.WriteFile(filepath.Join(user, "bin", "nxy.cmd"), b, 0o755); err != nil {
		t.Fatal(err)
	}
}

func wantRun(t *testing.T, r result, code int, out string) {
	t.Helper()
	if r.code != code || r.stdout != out {
		t.Fatalf("code=%d stdout=%q stderr=%q, want %d %q", r.code, r.stdout, r.stderr, code, out)
	}
}

func TestShellLauncher(t *testing.T) {
	fake := buildInstalled(t)
	nxy := buildNxy(t, "3.0.0")

	for _, c := range consoles(t) {
		for _, plugin := range []string{"", "2.9.0", newPlugin} {
			t.Run(c.name+"/plugin "+plugin, func(t *testing.T) {
				user := userFolder(t)
				installShell(t, user, fake, "3.1.0-beta.1", "3.0.0")
				if plugin != "" {
					installPlugin(t, user, fake, plugin)
				}
				fail := map[string]string{"NXY_FAKE_EXIT": "3"}
				const own = "shell/3.1.0-beta.1"
				for _, args := range [][]string{
					{"shell", "--resume", "abc"}, {"update"}, {"update", "--channel", "beta"},
					{"config", "show"}, {"version", "--x"},
				} {
					wantRun(t, c.run(t, user, "hola", fail, args...), 3, own+"|"+strings.Join(args, ",")+"|hola|")
				}
				wantRun(t, c.run(t, user, "", nil), 0, own+"|||")
				// the hooks and the commands of the plugin never reach the beta of the shell
				to := own
				if plugin != "" {
					to = "bin/" + plugin
				}
				for _, args := range [][]string{{"hook"}, {"stats"}, {"locate", "where"}} {
					wantRun(t, c.run(t, user, "{}", fail, args...), 3, to+"|"+strings.Join(args, ",")+"|{}|")
				}
			})
		}
	}

	t.Run("launchers", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "shell")
		if err := update.Launchers(dir); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		for _, name := range []string{"nxy", "nxy.cmd"} {
			path := filepath.Join(dir, "bin", name)
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// no console garbles it, and sh takes no CR
			if strings.ContainsFunc(string(b), func(r rune) bool { return r == '\r' || r > unicode.MaxASCII }) {
				t.Errorf("%s is not plain ASCII with LF", name)
			}
			if strings.Contains(string(b), "{none}") {
				t.Errorf("%s lacks its text", name)
			}
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
		if err := update.Launchers(dir); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"nxy", "nxy.cmd"} {
			st, err := os.Stat(filepath.Join(dir, "bin", name))
			if err != nil || time.Since(st.ModTime()) < time.Minute {
				t.Errorf("%s was written again without changes (%v)", name, err)
			}
		}
		for _, lang := range []string{"es", "en"} {
			text := words.New(lang).Say("shell.launch.none")
			if strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII || strings.ContainsRune("&|<>^%!\"'", r) }) {
				t.Errorf("a console would not show as it is: %q", text)
			}
		}
	})

	t.Run("shell copy", func(t *testing.T) {
		user := userFolder(t)
		installShell(t, user, nxy, "3.0.0")
		if err := os.WriteFile(filepath.Join(user, "config.json"), []byte(`{"shell":{"lang":"es"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		es := words.New("es")
		program := filepath.Join(user, "shell", "3.0.0", exeName("nxy"))
		run := func(args ...string) result {
			return runProgram(t, user, map[string]string{"NXY_HOME": user}, hookJSON, append([]string{program}, args...)...)
		}
		for _, name := range []string{"hook", "stats", "mem", "feature", "statusline", "view"} {
			r := run(name)
			want := es.Say("shell.plugin.command", "command", name)
			if r.code != 1 || r.stdout != "" || strings.TrimSpace(r.stderr) != want {
				t.Errorf("%s: code=%d stdout=%q stderr=%q", name, r.code, r.stdout, r.stderr)
			}
		}
		for _, args := range [][]string{nil, {"nothing"}} {
			r := run(args...)
			if r.code != 1 || strings.TrimSpace(r.stderr) != es.Say("shell.plugin.commands") {
				t.Errorf("%v: code=%d stderr=%q", args, r.code, r.stderr)
			}
		}
		if r := run("version"); r.code != 0 || strings.TrimSpace(r.stdout) != "3.0.0" || r.stderr != "" {
			t.Errorf("version: code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
		}
		if r := run("config", "show"); r.code != 0 {
			t.Errorf("config: code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
		}
		if _, err := os.Stat(filepath.Join(user, "nxy.db")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the shell made nxy.db (%v)", err)
		}
	})

	t.Run("plugin copy", func(t *testing.T) {
		user := userFolder(t)
		installShell(t, user, fake, "3.0.0")
		program := filepath.Join(user, "bin", "3.2.0", exeName("nxy")) // higher than the shell's
		copyFile(t, buildNxy(t, "3.2.0"), program)
		env := map[string]string{"NXY_HOME": user, "NXY_FAKE_EXIT": "3"}
		for _, args := range [][]string{{"shell", "--model", "a b/c&d"}, {"update", "--back"}} {
			r := runProgram(t, user, env, "hola", append([]string{program}, args...)...)
			wantRun(t, r, 3, "shell/3.0.0|"+strings.Join(args, ",")+"|hola|")
		}
		wantRun(t, runProgram(t, user, env, "", program, "version"), 0, "3.2.0\n")

		own := filepath.Join(user, "dev", exeName("nxy"))
		copyFile(t, nxy, own)
		if r := runProgram(t, user, env, "", own, "shell", "-h"); strings.Contains(r.stdout, "shell/3.0.0") {
			t.Errorf("a build of one's own handed the shell over: %q", r.stdout)
		}
		if err := os.RemoveAll(filepath.Join(user, "shell")); err != nil {
			t.Fatal(err)
		}
		if r := runProgram(t, user, env, "", program, "shell", "-h"); r.code != 1 || !strings.Contains(r.stderr, "nxy shell") {
			t.Errorf("without the shell: code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
		}
	})
}

// tree is every file of dir with its content.
func tree(t *testing.T, dir string) string {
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

func TestShellApart(t *testing.T) {
	fake := buildInstalled(t)
	nxy := buildNxy(t, "3.0.0")

	for _, c := range consoles(t) {
		t.Run(c.name+"/updates", func(t *testing.T) {
			if _, err := exec.LookPath("curl"); err != nil {
				t.Skip("no curl")
			}
			user := userFolder(t)
			installShell(t, user, fake, "3.0.0")
			installPlugin(t, user, fake, "2.9.0")
			shellWas := tree(t, filepath.Join(user, "shell"))

			// the plugin moves on: it downloads its binary and cleans the older ones
			installPlugin(t, user, fake, newPlugin)
			program := filepath.Join(user, "bin", newPlugin, exeName("nxy"))
			if err := os.RemoveAll(filepath.Dir(program)); err != nil {
				t.Fatal(err)
			}
			rel, asset := releaseDir(t, fake, false)
			next := strings.Replace(asset, version.Version, newPlugin, 1)
			if err := os.Rename(filepath.Join(rel, asset), filepath.Join(rel, next)); err != nil {
				t.Fatal(err)
			}
			sums, err := os.ReadFile(filepath.Join(rel, "checksums.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(rel, "checksums.txt"), bytes.Replace(sums, []byte(asset), []byte(next), 1), 0o644); err != nil {
				t.Fatal(err)
			}
			wantRun(t, c.run(t, user, "", map[string]string{"NXY_RELEASE_URL": fileURL(rel)}, "stats"), 0, "bin/"+newPlugin+"|stats||")
			if _, err := os.Stat(filepath.Join(user, "bin", "2.9.0")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the plugin did not clean its old version (%v)", err)
			}
			if got := tree(t, filepath.Join(user, "shell")); got != shellWas {
				t.Errorf("updating the plugin changed the shell:\n%s\nwas\n%s", got, shellWas)
			}

			// and the other way round
			pluginWas := tree(t, filepath.Join(user, "bin"))
			installShell(t, user, fake, "3.1.0", "3.0.0")
			wantRun(t, c.run(t, user, "", nil, "shell"), 0, "shell/3.1.0|shell||")
			if got := tree(t, filepath.Join(user, "bin")); got != pluginWas {
				t.Errorf("updating the shell changed the plugin:\n%s\nwas\n%s", got, pluginWas)
			}

			// without one, the other goes on
			if err := os.RemoveAll(filepath.Join(user, "bin")); err != nil {
				t.Fatal(err)
			}
			wantRun(t, c.run(t, user, "", nil, "shell"), 0, "shell/3.1.0|shell||")
			wantRun(t, c.run(t, user, "", nil, "stats"), 0, "shell/3.1.0|stats||")
		})

		t.Run(c.name+"/broken", func(t *testing.T) {
			user := userFolder(t)
			installShell(t, user, fake, "3.1.0", "3.0.0")
			current := filepath.Join(user, "shell", "3.1.0", exeName("nxy"))
			damage := func() {
				if err := os.WriteFile(current, []byte("this is not an executable\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, breaks := range []func(){damage, func() {
				if err := os.Remove(current); err != nil {
					t.Fatal(err)
				}
			}} {
				breaks()
				wantRun(t, c.run(t, user, "hola", nil, "shell"), 0, "shell/3.0.0|shell|hola|3.1.0")
				wantRun(t, c.run(t, user, "", nil, "update", "--back"), 0, "shell/3.0.0|update,--back||")
			}
			// a good one in use: --back still runs the previous one
			copyFile(t, fake, current)
			wantRun(t, c.run(t, user, "", nil, "update", "--back"), 0, "shell/3.0.0|update,--back||")
			wantRun(t, c.run(t, user, "", nil, "update"), 0, "shell/3.1.0|update||")

			if err := os.RemoveAll(filepath.Join(user, "shell", "3.0.0")); err != nil {
				t.Fatal(err)
			}
			damage()
			r := c.run(t, user, "", nil, "shell")
			if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "/main/install/nxy.") {
				t.Fatalf("none starts: code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
			}
			if !strings.Contains(r.stderr, "nxy: ") {
				t.Errorf("stderr=%q", r.stderr)
			}
		})
	}

	t.Run("said", func(t *testing.T) {
		user := userFolder(t)
		installShell(t, user, nxy, "3.0.0")
		if err := os.WriteFile(filepath.Join(user, "config.json"), []byte(`{"shell":{"lang":"es"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		program := filepath.Join(user, "shell", "3.0.0", exeName("nxy"))
		r := runProgram(t, user, map[string]string{"NXY_HOME": user, update.FailedEnv: "3.1.0"}, "", program, "version")
		want := words.New("es").Say("shell.launch.failed", "version", "3.1.0", "running", "3.0.0")
		if r.code != 0 || strings.TrimSpace(r.stdout) != "3.0.0" || strings.TrimSpace(r.stderr) != want {
			t.Errorf("code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
		}
	})
}
