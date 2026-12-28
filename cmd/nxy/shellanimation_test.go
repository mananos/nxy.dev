package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAnimationOff(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	if !shellAnimation(dir) {
		t.Error("it does not come on")
	}
	mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"animation":false}}`)
	if shellAnimation(dir) {
		t.Error("shell.animation=false is not taken")
	}
}

func TestSoundOff(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	if !shellSound(dir) {
		t.Error("it does not sound")
	}
	mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"sound":false}}`)
	if shellSound(dir) {
		t.Error("shell.sound=false is not taken")
	}
}

// TestShellWebOff: a missing search of the web is told on opening, unless
// shell.web turns it off, which Pi is told too.
func TestShellWebOff(t *testing.T) {
	w := newShellWorld(t)
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir()) // without the search of the web
	mustWrite(t, installedPiSession(), "")       // the file the fake says it goes on by
	excluded := func() bool {
		calls := piCalls(t)
		return len(calls) > 0 && slices.Contains(calls[len(calls)-1].Args, "--exclude-tools")
	}
	const missing = "No está la búsqueda en la web"

	code, out, errs := w.plain("hola\n")
	if code != 0 || out != "eco:hola\n" || !strings.Contains(errs, missing) ||
		!strings.Contains(errs, "nxy shell --check") || !strings.Contains(errs, "nxy config set shell.web false") {
		t.Errorf("exit %d, %q, %q", code, out, errs)
	}
	if excluded() {
		t.Error("the tools of the web were left out")
	}

	mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"web":false}}`)
	code, out, errs = w.plain("hola\n")
	if code != 0 || out != "eco:hola\n" || strings.Contains(errs, missing) {
		t.Errorf("off: exit %d, %q, %q", code, out, errs)
	}
	if !excluded() {
		t.Error("off: Pi was not told")
	}
}
