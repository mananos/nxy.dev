package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestShellWebAnswers: the yes to the web is kept in the folder of nxy. The yes
// to a searcher of before does not count and is not lost, and a broken file has
// no yes.
func TestShellWebAnswers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	path := filepath.Join(home, "shell", "web.json")

	if webAnswers().Allowed() {
		t.Error("a yes without a file")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"searchers":["exa"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if webAnswers().Allowed() {
		t.Error("the yes to a searcher counts")
	}
	if err := webAnswers().Allow(); err != nil {
		t.Fatal(err)
	}
	if !webAnswers().Allowed() {
		t.Error("the yes was not kept")
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), `"exa"`) {
		t.Errorf("the list of before: %s %v", data, err)
	}

	if err := os.WriteFile(path, []byte(`{"allowed":true`), 0o600); err != nil {
		t.Fatal(err)
	}
	if webAnswers().Allowed() {
		t.Error("a yes in a broken file")
	}
	if err := webAnswers().Allow(); err != nil || !webAnswers().Allowed() {
		t.Errorf("after a broken file: %v", err)
	}
}

// TestShellWebReview: without a terminal nobody could answer the page of review
// of the web, and Pi is told not to open it; with one, the person decides.
func TestShellWebReview(t *testing.T) {
	w := newShellWorld(t)
	told := func(want string) {
		t.Helper()
		runs := w.calls("pi")
		if got := runs[len(runs)-1].Review; got != want {
			t.Errorf("Pi was told %q of the review, want %q", got, want)
		}
	}
	if code, out, errs := w.plain("hola\n"); code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	told("off")

	w.open()
	told("")
	w.quit()
}
