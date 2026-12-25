package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/ptytest"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestShellUpdate is /update in an installed shell: it downloads, and the new
// version is the one that opens next; --back returns to the one before.
func TestShellUpdate(t *testing.T) {
	stable, next := buildNxy(t, "3.0.0"), buildNxy(t, "3.1.0-beta.1")
	es := words.New("es")
	w := newShellWorld(t)
	installShell(t, w.home, stable, "3.0.0")
	dir := filepath.Join(w.home, "shell")
	if _, err := update.Choose(dir, "beta", ""); err != nil {
		t.Fatal(err)
	}
	g := fakeGitHub(t, next, published{V: "3.1.0-beta.1", Notes: "Charlas más rápidas."})
	t.Setenv("NXY_UPDATE_URL", g.Server.URL)

	// open types nxy shell, through the launcher of the shell.
	open := func() {
		t.Helper()
		argv := []string{filepath.Join(dir, "bin", "nxy")}
		if runtime.GOOS == "windows" {
			argv = []string{"cmd.exe", "/d", "/c", filepath.Join(dir, "bin", "nxy.cmd")}
		}
		s, err := ptytest.Start(append(argv, "shell", "--lang", "es"), []string{shellTestVar + "=1"}, 120, 30)
		if errors.Is(err, ptytest.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		w.s = s
		w.expect("Uno")
	}
	trial := es.Say("shell.trial", "version", "3.1.0-beta.1")

	open()
	w.send("/update\r")
	w.showing("Charlas más rápidas.", es.Say("shell.update.yes"))
	w.send("\x1b[A")
	w.send("\r")
	w.showing("Listo: la 3.1.0-beta.1")
	if strings.Contains(w.s.Shown(), trial) {
		t.Errorf("the new one is used before opening again:\n%s", w.s.Shown())
	}
	w.quit()

	open()
	w.showing(trial)
	w.quit()

	r := runProgram(t, w.home, map[string]string{"NXY_HOME": w.home}, "",
		filepath.Join(dir, "3.1.0-beta.1", exeName("nxy")), "update", "--lang", "es", "--back")
	if r.Code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
	}
	open()
	if strings.Contains(w.s.Shown(), trial) {
		t.Errorf("--back did not return:\n%s", w.s.Shown())
	}
	w.quit()
}
