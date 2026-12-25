package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestShellFiles(t *testing.T) {
	project := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
		for _, name := range []string{
			"a.txt", "src/b.go", ".env", ".env.example", "id.key", "cert.pem", "auth.json", ".ssh/config",
			"gcloud/token", "node_modules/x.js", ".hidden/y", "ignored.log",
		} {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	check := func(t *testing.T, dir string, want []string) {
		t.Helper()
		got := shellFiles(context.Background(), dir)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("files %q, want %q", got, want)
		}
	}

	t.Run("without git it walks the folder", func(t *testing.T) {
		check(t, project(t), []string{"a.txt", "src/b.go", ".env.example", "ignored.log"})
	})

	t.Run("with git it follows what is ignored", func(t *testing.T) {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("no git")
		}
		dir := project(t)
		if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.log\nnode_modules/\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
		check(t, dir, []string{"a.txt", "src/b.go", ".env.example", ".hidden/y", ".gitignore"})
	})
}
