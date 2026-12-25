// Package install tests what is installed, running the built programs: the line
// that installs the shell, its launchers and its updates.
package install

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/programtest"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

type (
	result    = programtest.Result
	github    = programtest.GitHub
	published = programtest.Release
	docLines  = programtest.DocLines
)

var (
	repoRoot       = programtest.RepoRoot
	exeName        = programtest.ExeName
	shells         = programtest.Shells
	consoles       = programtest.Consoles
	copyFile       = programtest.CopyFile
	runProgram     = programtest.RunProgram
	wantRun        = programtest.WantRun
	userFolder     = programtest.UserFolder
	installShell   = programtest.InstallShell
	installPlugin  = programtest.InstallPlugin
	tree           = programtest.Tree
	releaseDir     = programtest.ReleaseDir
	fileURL        = programtest.FileURL
	fakeGitHub     = programtest.FakeGitHub
	installLines   = programtest.InstallLines
	buildInstalled = programtest.BuildInstalled
	buildNxy       = programtest.BuildNxy
)

func TestMain(m *testing.M) { programtest.Main(m) }

const newPlugin = "9.0.0"

func TestShellLauncher(t *testing.T) {
	fake := buildInstalled(t)
	nxy := buildNxy(t, "3.0.0")

	for _, c := range consoles(t) {
		for _, plugin := range []string{"", "2.9.0", newPlugin} {
			t.Run(c.Name+"/plugin "+plugin, func(t *testing.T) {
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
					wantRun(t, c.Run(t, user, "hola", fail, args...), 3, own+"|"+strings.Join(args, ",")+"|hola|")
				}
				wantRun(t, c.Run(t, user, "", nil), 0, own+"|||")
				// the hooks and the commands of the plugin never reach the beta of the shell
				to := own
				if plugin != "" {
					to = "bin/" + plugin
				}
				for _, args := range [][]string{{"hook"}, {"stats"}, {"locate", "where"}} {
					wantRun(t, c.Run(t, user, "{}", fail, args...), 3, to+"|"+strings.Join(args, ",")+"|{}|")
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
			return runProgram(t, user, map[string]string{"NXY_HOME": user}, programtest.HookJSON, append([]string{program}, args...)...)
		}
		for _, name := range []string{"hook", "stats", "mem", "feature", "statusline", "view"} {
			r := run(name)
			want := es.Say("shell.plugin.command", "command", name)
			if r.Code != 1 || r.Stdout != "" || strings.TrimSpace(r.Stderr) != want {
				t.Errorf("%s: code=%d stdout=%q stderr=%q", name, r.Code, r.Stdout, r.Stderr)
			}
		}
		for _, args := range [][]string{nil, {"nothing"}} {
			r := run(args...)
			if r.Code != 1 || strings.TrimSpace(r.Stderr) != es.Say("shell.plugin.commands") {
				t.Errorf("%v: code=%d stderr=%q", args, r.Code, r.Stderr)
			}
		}
		if r := run("version"); r.Code != 0 || strings.TrimSpace(r.Stdout) != "3.0.0" || r.Stderr != "" {
			t.Errorf("version: code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
		}
		if r := run("config", "show"); r.Code != 0 {
			t.Errorf("config: code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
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
		if r := runProgram(t, user, env, "", own, "shell", "-h"); strings.Contains(r.Stdout, "shell/3.0.0") {
			t.Errorf("a build of one's own handed the shell over: %q", r.Stdout)
		}
		if err := os.RemoveAll(filepath.Join(user, "shell")); err != nil {
			t.Fatal(err)
		}
		if r := runProgram(t, user, env, "", program, "shell", "-h"); r.Code != 0 || !strings.Contains(r.Stdout, "nxy shell") {
			t.Errorf("without the shell: code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
		}
	})
}

func TestShellApart(t *testing.T) {
	fake := buildInstalled(t)
	nxy := buildNxy(t, "3.0.0")

	for _, c := range consoles(t) {
		t.Run(c.Name+"/updates", func(t *testing.T) {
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
			wantRun(t, c.Run(t, user, "", map[string]string{"NXY_RELEASE_URL": fileURL(rel)}, "stats"), 0, "bin/"+newPlugin+"|stats||")
			if _, err := os.Stat(filepath.Join(user, "bin", "2.9.0")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the plugin did not clean its old version (%v)", err)
			}
			if got := tree(t, filepath.Join(user, "shell")); got != shellWas {
				t.Errorf("updating the plugin changed the shell:\n%s\nwas\n%s", got, shellWas)
			}

			// and the other way round
			pluginWas := tree(t, filepath.Join(user, "bin"))
			installShell(t, user, fake, "3.1.0", "3.0.0")
			wantRun(t, c.Run(t, user, "", nil, "shell"), 0, "shell/3.1.0|shell||")
			if got := tree(t, filepath.Join(user, "bin")); got != pluginWas {
				t.Errorf("updating the shell changed the plugin:\n%s\nwas\n%s", got, pluginWas)
			}

			// without one, the other goes on
			if err := os.RemoveAll(filepath.Join(user, "bin")); err != nil {
				t.Fatal(err)
			}
			wantRun(t, c.Run(t, user, "", nil, "shell"), 0, "shell/3.1.0|shell||")
			wantRun(t, c.Run(t, user, "", nil, "stats"), 0, "shell/3.1.0|stats||")
		})

		t.Run(c.Name+"/broken", func(t *testing.T) {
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
				wantRun(t, c.Run(t, user, "hola", nil, "shell"), 0, "shell/3.0.0|shell|hola|3.1.0")
				wantRun(t, c.Run(t, user, "", nil, "update", "--back"), 0, "shell/3.0.0|update,--back||")
			}
			// a good one in use: --back still runs the previous one
			copyFile(t, fake, current)
			wantRun(t, c.Run(t, user, "", nil, "update", "--back"), 0, "shell/3.0.0|update,--back||")
			wantRun(t, c.Run(t, user, "", nil, "update"), 0, "shell/3.1.0|update||")

			if err := os.RemoveAll(filepath.Join(user, "shell", "3.0.0")); err != nil {
				t.Fatal(err)
			}
			damage()
			r := c.Run(t, user, "", nil, "shell")
			if r.Code != 1 || r.Stdout != "" || !strings.Contains(r.Stderr, "/main/install/nxy.") {
				t.Fatalf("none starts: code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			if !strings.Contains(r.Stderr, "nxy: ") {
				t.Errorf("stderr=%q", r.Stderr)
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
		if r.Code != 0 || strings.TrimSpace(r.Stdout) != "3.0.0" || strings.TrimSpace(r.Stderr) != want {
			t.Errorf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
		}
	})
}
