package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/setup"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestShellSetup(t *testing.T) {
	es := words.New("es")
	real := version.Version
	t.Cleanup(func() { version.Version = real })

	// home is an empty user folder, without node nor Pi.
	home := func(t *testing.T) (user, shell string) {
		t.Helper()
		isolate(t)
		t.Setenv(shellTestVar, "1") // the installed copy of this binary answers version
		user = os.Getenv("NXY_HOME")
		t.Setenv("PATH", t.TempDir())
		t.Setenv("NXY_PI", "")
		version.Version = "3.0.0"
		return user, filepath.Join(user, "shell")
	}
	install := func(t *testing.T, args ...string) (int, string) {
		t.Helper()
		code, out, errb := runCmd(t, "", append([]string{"update", "--setup", "--lang", "es"}, args...)...)
		return code, out + errb
	}
	ok := func(t *testing.T, args ...string) string {
		t.Helper()
		code, out := install(t, args...)
		if code != 0 {
			t.Fatalf("code=%d: %s", code, out)
		}
		return out
	}
	state := func(t *testing.T, shell, channel, current, previous string) {
		t.Helper()
		s, err := update.ReadState(shell)
		if err != nil {
			t.Fatal(err)
		}
		if s.Channel != channel || s.Current != current || s.Previous != previous {
			t.Errorf("state: channel=%q current=%q previous=%q, want %q %q %q", s.Channel, s.Current, s.Previous, channel, current, previous)
		}
	}
	read := func(t *testing.T, path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("fresh", func(t *testing.T) {
		user, shell := home(t)
		calls := noInstall(t, setup.RunResult{OK: true})
		out := ok(t)
		state(t, shell, "stable", "3.0.0", "")
		for _, path := range []string{filepath.Join(shell, "3.0.0", exeName("nxy")), filepath.Join(shell, "bin", "nxy"), filepath.Join(shell, "bin", "nxy.cmd")} {
			if _, err := os.Stat(path); err != nil {
				t.Error(err)
			}
		}
		if len(*calls) != 1 || (*calls)[0].Tool != "path" || (*calls)[0].Action != "install" {
			t.Fatalf("plans: %+v", *calls)
		}
		folder := filepath.Join(shell, "bin")
		for _, text := range []string{
			es.Say("update.setup.done", "version", "3.0.0", "channel", "stable", "folder", shell),
			es.Say("update.setup.path_added", "folder", folder),
			es.Say("shell.first.setup"),
		} {
			if !strings.Contains(out, text) {
				t.Errorf("does not say %q:\n%s", text, out)
			}
		}
		if strings.Contains(out, "plugin de Claude Code sigue") {
			t.Errorf("there is no plugin:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(user, "bin")); err == nil {
			t.Error("made the folder of the plugin")
		}
		if _, err := os.Stat(filepath.Join(user, "nxy.db")); err == nil {
			t.Error("made nxy.db")
		}
	})

	t.Run("with the plugin", func(t *testing.T) {
		user, _ := home(t)
		noInstall(t, setup.RunResult{OK: true})
		write(t, filepath.Join(user, "bin", "2.9.0", exeName("nxy")), "old")
		write(t, filepath.Join(user, "bin", "nxy.cmd"), "shim")
		was := tree(t, filepath.Join(user, "bin"))
		out := ok(t)
		if !strings.Contains(out, es.Say("update.setup.plugin", "version", "2.9.0")) {
			t.Errorf("says nothing of the plugin:\n%s", out)
		}
		if got := tree(t, filepath.Join(user, "bin")); got != was {
			t.Errorf("the plugin changed:\n%s\nwas\n%s", got, was)
		}
	})

	t.Run("no path", func(t *testing.T) {
		_, shell := home(t)
		calls := noInstall(t, setup.RunResult{OK: true})
		out := ok(t, "--no-path")
		if len(*calls) != 0 || !strings.Contains(out, es.Say("update.setup.no_path", "folder", filepath.Join(shell, "bin"))) {
			t.Errorf("%d plans:\n%s", len(*calls), out)
		}
		if code, out, errb := runCmd(t, "", "update", "--no-path", "--lang", "es"); code != 1 || !strings.Contains(errb, es.Say("update.usage")) {
			t.Errorf("--no-path alone: %d %q %q", code, out, errb)
		}
	})

	t.Run("node and Pi", func(t *testing.T) {
		home(t)
		noInstall(t, setup.RunResult{OK: true})
		pkg := t.TempDir()
		write(t, filepath.Join(pkg, "package.json"), `{"version":"99.0.0"}`)
		cli := filepath.Join(pkg, "dist", "bundle", "cli.js")
		write(t, cli, "")

		t.Setenv("NXY_PI", cli)
		out := ok(t)
		if !strings.Contains(out, es.Say("shell.first.setup")) {
			t.Errorf("without node:\n%s", out)
		}
		bin := t.TempDir()
		write(t, filepath.Join(bin, exeName("node")), "")
		t.Setenv("PATH", bin)
		t.Setenv("NXY_PI", "")
		out = ok(t)
		if !strings.Contains(out, es.Say("shell.first.setup")) {
			t.Errorf("without Pi:\n%s", out)
		}
		// a node that answers its version: this binary
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(bin, exeName("node"))); err != nil {
			t.Fatal(err)
		}
		copyExecutable(t, self, filepath.Join(bin, exeName("node")))
		t.Setenv("NXY_PI", cli)
		if out = ok(t); strings.Contains(out, es.Say("shell.first.setup")) {
			t.Errorf("nothing is missing:\n%s", out)
		}

		for _, said := range []*words.Words{es, words.New("en")} {
			if !strings.Contains(said.Say("pi.locate.hint"), "npm i -g @earendil-works/pi-coding-agent") || !strings.Contains(said.Say("pi.no_node"), "https://nodejs.org") {
				t.Errorf("%s: %q %q", said.Lang(), said.Say("pi.locate.hint"), said.Say("pi.no_node"))
			}
		}
	})

	t.Run("repair and channel", func(t *testing.T) {
		_, shell := home(t)
		noInstall(t, setup.RunResult{OK: true})
		ok(t)
		program := filepath.Join(shell, "3.0.0", exeName("nxy"))
		good := read(t, program)
		launcher := read(t, filepath.Join(shell, "bin", "nxy"))
		write(t, program, "broken")
		write(t, filepath.Join(shell, "bin", "nxy"), "broken")
		ok(t)
		if read(t, program) != good || read(t, filepath.Join(shell, "bin", "nxy")) != launcher {
			t.Error("not repaired")
		}
		state(t, shell, "stable", "3.0.0", "")

		version.Version = "3.1.0-beta.1"
		ok(t, "--channel", "beta")
		state(t, shell, "beta", "3.1.0-beta.1", "3.0.0")
		version.Version = "3.0.0"
		ok(t) // nothing asked for is stable
		state(t, shell, "stable", "3.0.0", "3.1.0-beta.1")
	})

	t.Run("a step fails", func(t *testing.T) {
		_, shell := home(t)
		calls := noInstall(t, setup.RunResult{FailedAt: "path", Tail: "denied"})
		code, out := install(t)
		if code != 1 || !strings.Contains(out, "denied") {
			t.Fatalf("code=%d: %s", code, out)
		}
		if _, err := os.Stat(shell); err == nil {
			t.Errorf("a fresh install left:\n%s", tree(t, shell))
		}
		if len(*calls) != 2 || (*calls)[1].Action != "remove" {
			t.Errorf("the PATH was not undone: %+v", *calls)
		}

		// over an installed one, another version
		for step, block := range map[string]func(t *testing.T){
			"copy": func(t *testing.T) { write(t, filepath.Join(shell, "3.1.0"), "in the way") },
			"launchers": func(t *testing.T) {
				path := filepath.Join(shell, "bin", "nxy.cmd")
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(path, "in the way"), "x")
			},
			"path":  func(t *testing.T) { noInstall(t, setup.RunResult{FailedAt: "path"}) },
			"state": func(t *testing.T) { write(t, filepath.Join(shell, fmt.Sprintf("state.%d.tmp", os.Getpid()), "x"), "x") },
		} {
			t.Run(step, func(t *testing.T) {
				_, shell = home(t)
				noInstall(t, setup.RunResult{OK: true})
				ok(t)
				write(t, filepath.Join(shell, "bin", "nxy"), "an older launcher\n")
				block(t)
				was := tree(t, shell)
				version.Version = "3.1.0"
				code, out := install(t)
				if code != 1 || !strings.Contains(out, "nxy update: ") {
					t.Fatalf("code=%d: %s", code, out)
				}
				if got := tree(t, shell); got != was {
					t.Errorf("the shell changed:\n%s\nwas\n%s", got, was)
				}
				if st, err := os.Stat(filepath.Join(shell, "3.1.0")); err == nil && st.IsDir() {
					t.Error("left the folder of the version")
				}
			})
		}
	})

	t.Run("the installed one runs", func(t *testing.T) {
		nxy := buildNxy(t, "3.0.0")
		for _, c := range consoles(t) {
			user := userFolder(t)
			r := runProgram(t, t.TempDir(), map[string]string{"NXY_HOME": user, "HOME": t.TempDir()}, "", nxy, "update", "--setup", "--no-path", "--lang", "es")
			if r.Code != 0 {
				t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
			}
			wantRun(t, c.Run(t, user, "", nil, "version"), 0, "3.0.0\n")
		}
	})
}
