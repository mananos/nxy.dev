package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/kit"
)

// TestShellWebOffer: with Pi and without the search of the web, opening on a
// terminal offers it once.
func TestShellWebOffer(t *testing.T) {
	const ask, notice = "¿Instalo la búsqueda en la web?", "No está la búsqueda en la web"
	const failed = "No se pudo instalar la búsqueda en la web"
	engine := []string{"node/" + kit.NodeVersion, "pi/" + pi.TestedVersion}

	w := newBareWorld(t)
	w.start("--check")
	w.answer(question, yesKeys)
	w.ends(0)

	mark := filepath.Join(w.home, "shell", "web.json")
	entry := filepath.Join(w.tools, "web-access", webTested, "node_modules", "pi-web-access", "dist", "index.js")
	remove := func(paths ...string) {
		t.Helper()
		for _, path := range paths {
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
		}
	}
	// lacks leaves Pi without the search, never offered
	lacks := func() {
		t.Helper()
		remove(filepath.Join(w.tools, "web-access"), mark)
	}
	// silent opens with nothing asked nor told of the search
	silent := func() {
		t.Helper()
		w.open()
		w.quit()
		for _, text := range []string{ask, notice, "quedó incompleta"} {
			if strings.Contains(w.s.Output(), text) {
				t.Errorf("says %q:\n%s", text, w.s.Output())
			}
		}
	}

	// installed: nothing is asked
	remove(mark)
	silent()

	// a no opens all the same, and is not asked nor told again
	lacks()
	asked := w.asked.Load()
	w.start()
	for _, text := range []string{"pi-web-access " + webTested + ", unos", "registry.npmjs.org", "Sí, instalarla", "Ahora no"} {
		w.expect(text)
	}
	w.showing(ask)
	if w.asked.Load() != asked {
		t.Fatal("it downloaded before the answer")
	}
	w.answer(ask, "\r") // «Ahora no» comes marked
	w.expect("Uno")
	w.quit()
	w.installed(engine...)
	if strings.Contains(w.s.Output(), notice) {
		t.Errorf("warns after the no:\n%s", w.s.Output())
	}
	silent()
	// it stays to be installed with --check
	w.start("--check")
	w.answer(question, "\r")
	w.ends(0)

	// a yes installs it and opens
	lacks()
	w.start()
	w.answer(ask, yesKeys)
	w.expect("Uno")
	w.quit()
	w.installed(bothNew...)

	// an incomplete one is offered too
	remove(entry, mark)
	w.start()
	w.expect("incompleta")
	w.answer(ask, yesKeys)
	w.expect("Uno")
	w.quit()
	if _, err := os.Stat(entry); err != nil {
		t.Error(err)
	}

	// a failure opens all the same, once
	lacks()
	t.Setenv(fakeNPMVar, "fail-web")
	w.start()
	w.answer(ask, yesKeys)
	w.expect(failed)
	w.expect("Uno")
	w.quit()
	w.installed(engine...)
	silent()
	t.Setenv(fakeNPMVar, "")

	// without a terminal, or turned off, nothing is asked nor installed
	lacks()
	asked = w.asked.Load()
	code, out, errs := runCmd(t, "s\n", "shell", "--lang", "es")
	if code != 0 || strings.Contains(out+errs, ask) || !strings.Contains(errs, notice) {
		t.Errorf("no terminal: exit %d, %q, %q", code, out, errs)
	}
	mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"web":false}}`)
	silent()
	w.installed(engine...)
	if _, err := os.Stat(mark); err == nil || w.asked.Load() != asked {
		t.Errorf("marked or downloaded: %d, %d", asked, w.asked.Load())
	}

	// refused or failed along with Pi, it counts as offered
	w = newBareWorld(t)
	t.Setenv(fakeNPMVar, "fail-web")
	w.start()
	w.answer(question, yesKeys)
	w.expect("Uno")
	w.quit()
	t.Setenv(fakeNPMVar, "")
	silent()
}
