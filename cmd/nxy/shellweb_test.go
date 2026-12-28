package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestShellWebAnswers: the yes to each searcher is kept in the folder of nxy,
// and a broken file has none.
func TestShellWebAnswers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	path := filepath.Join(home, "shell", "web.json")

	first, second := webAnswers(), webAnswers()
	if first.Allowed("exa") {
		t.Error("a yes without a file")
	}
	if err := first.Allow("exa"); err != nil {
		t.Fatal(err)
	}
	if err := second.Allow("brave", "exa"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"exa": true, "brave": true, "tavily": false} {
		if got := webAnswers().Allowed(name); got != want {
			t.Errorf("%s = %v", name, got)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}

	if err := os.WriteFile(path, []byte(`{"searchers":["exa"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if webAnswers().Allowed("exa") {
		t.Error("a yes in a broken file")
	}
	if err := first.Allow("kagi"); err != nil || !webAnswers().Allowed("kagi") {
		t.Errorf("after a broken file: %v", err)
	}
}
