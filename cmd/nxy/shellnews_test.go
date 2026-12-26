package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/ptytest"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// startProgram is start with that nxy instead of the test binary.
func (w *shellWorld) startProgram(program string) {
	w.t.Helper()
	s, err := ptytest.Start([]string{program, "shell", "--lang", "es"}, []string{shellTestVar + "=1"}, 120, 30)
	if errors.Is(err, ptytest.ErrUnsupported) {
		w.t.Skip(err)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(s.Close)
	w.s = s
	w.expect("Uno")
}

func TestShellNews(t *testing.T) {
	stable, beta := buildNxy(t, "3.0.0"), buildNxy(t, "3.1.0-beta.1")
	fake := buildInstalled(t)
	es := words.New("es")
	line := es.Say("shell.news", "version", "3.2.0")

	// on is an installed shell of version v, without the plugin, and its server.
	on := func(t *testing.T, program, v string) (*shellWorld, *github, string) {
		t.Helper()
		w := newShellWorld(t)
		installShell(t, w.home, program, v)
		g := fakeGitHub(t, fake, published{V: "3.2.0"})
		t.Setenv("NXY_UPDATE_URL", g.Server.URL)
		return w, g, filepath.Join(w.home, "shell", v, exeName("nxy"))
	}
	// quiet uses the shell and checks that it said nothing of versions.
	quiet := func(t *testing.T, w *shellWorld, program string) {
		t.Helper()
		w.startProgram(program)
		w.send("hola\r")
		w.expect("eco:hola")
		time.Sleep(time.Second)
		if got := w.s.Output(); strings.Contains(got, "/update") {
			t.Errorf("it says:\n%s", got)
		}
		w.quit()
	}

	t.Run("told, asking once a day", func(t *testing.T) {
		w, g, program := on(t, stable, "3.0.0")
		for range 2 {
			w.startProgram(program)
			w.showing(line)
			if strings.Contains(w.s.Shown(), es.Say("shell.trial", "version", "3.0.0")) {
				t.Errorf("a stable one in trial:\n%s", w.s.Shown())
			}
			w.quit()
		}
		if len(g.Asked) != 1 {
			t.Errorf("asked %v", g.Asked)
		}
		if _, err := os.Stat(filepath.Join(w.home, "shell", "3.2.0")); err == nil {
			t.Error("it installed")
		}
	})

	t.Run("a beta is seen", func(t *testing.T) {
		w, _, program := on(t, beta, "3.1.0-beta.1")
		w.startProgram(program)
		w.showing(es.Say("shell.trial", "version", "3.1.0-beta.1"), line)
		w.quit()
	})

	t.Run("turned off by the user, without the plugin", func(t *testing.T) {
		w, g, program := on(t, stable, "3.0.0")
		r := runProgram(t, w.home, map[string]string{"NXY_HOME": w.home}, "", program, "config", "set", "shell.updates", "false")
		if r.Code != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
		}
		// the repo does not turn it on again
		mustWrite(t, filepath.Join(".nxy", "config.json"), `{"shell":{"updates":true}}`)
		quiet(t, w, program)
		if len(g.Asked) != 0 {
			t.Errorf("asked %v", g.Asked)
		}
	})

	t.Run("turned off by the repo", func(t *testing.T) {
		w, g, program := on(t, stable, "3.0.0")
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"updates":true}}`)
		mustWrite(t, filepath.Join(".nxy", "config.json"), `{"shell":{"updates":false}}`)
		quiet(t, w, program)
		if len(g.Asked) != 0 {
			t.Errorf("asked %v", g.Asked)
		}
	})

	t.Run("without network", func(t *testing.T) {
		w, g, program := on(t, stable, "3.0.0")
		g.Server.Close()
		quiet(t, w, program)
	})

	t.Run("a copy that is not the installed one", func(t *testing.T) {
		w, g, _ := on(t, stable, "3.0.0")
		own := filepath.Join(w.home, "dev", exeName("nxy"))
		copyFile(t, stable, own)
		quiet(t, w, own)
		if len(g.Asked) != 0 {
			t.Errorf("asked %v", g.Asked)
		}
	})

	t.Run("without a terminal", func(t *testing.T) {
		w, g, program := on(t, stable, "3.0.0")
		env := map[string]string{}
		for _, kv := range os.Environ() {
			if k, v, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "NXY_") {
				env[k] = v
			}
		}
		env[shellTestVar] = "1"
		r := runProgram(t, ".", env, "hola\n", program, "shell", "--lang", "es")
		if r.Code != 0 || r.Stdout != "eco:hola\n" || len(g.Asked) != 0 {
			t.Errorf("code=%d stdout=%q stderr=%q asked %v (home %s)", r.Code, r.Stdout, r.Stderr, g.Asked, w.home)
		}
	})

	// plugged is on with the plugin of Claude Code installed in version v; the
	// last one it gives checks that nothing of it, nor the memory, changed.
	plugged := func(t *testing.T, v string) (*shellWorld, string, func()) {
		t.Helper()
		w, _, program := on(t, stable, "3.0.0")
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		plugins := filepath.Join(home, ".claude", "plugins")
		files := map[string]string{
			filepath.Join(plugins, "installed_plugins.json"):  `{"version":2,"plugins":{"nxy@nxy-dev":[{"scope":"user","version":"` + v + `"}]}}`,
			filepath.Join(plugins, "known_marketplaces.json"): `{"nxy-dev":{"source":{"source":"github","repo":"mananos/nxy.dev"}}}`,
			filepath.Join(w.home, "nxy.db"):                   "not a database",
		}
		for path, data := range files {
			mustWrite(t, path, data)
		}
		return w, program, func() {
			t.Helper()
			for path, data := range files {
				if got, err := os.ReadFile(path); err != nil || string(got) != data {
					t.Errorf("%s changed: %q %v", path, got, err)
				}
			}
		}
	}
	update := []string{"claude plugin marketplace update nxy-dev", "claude plugin update nxy@nxy-dev"}
	// silent uses the shell until it told the new version and checks that it did
	// not speak of the plugin.
	silent := func(t *testing.T, w *shellWorld, program string) {
		t.Helper()
		w.startProgram(program)
		w.showing(line)
		time.Sleep(time.Second)
		if got := w.s.Output(); strings.Contains(got, "claude plugin") {
			t.Errorf("it says:\n%s", got)
		}
		w.quit()
	}

	t.Run("an older plugin is told of once", func(t *testing.T) {
		w, program, untouched := plugged(t, "2.8.0")
		w.startProgram(program)
		w.showing(append([]string{"2.8.0"}, update...)...)
		w.quit()
		silent(t, w, program)
		untouched()
	})

	t.Run("a plugin up to date", func(t *testing.T) {
		w, program, untouched := plugged(t, "2.9.0")
		silent(t, w, program)
		untouched()
	})

	t.Run("an older plugin that a newer one answers for", func(t *testing.T) {
		w, program, untouched := plugged(t, "2.8.0")
		copyFile(t, stable, filepath.Join(w.home, "bin", "2.9.0", exeName("nxy")))
		silent(t, w, program)
		untouched()
	})
}
