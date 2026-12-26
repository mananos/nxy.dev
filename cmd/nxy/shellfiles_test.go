package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/words"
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

	t.Run("one chosen by hand is read from anywhere, without keys", func(t *testing.T) {
		dir, other := project(t), t.TempDir()
		t.Setenv("HOME", other)
		t.Setenv("USERPROFILE", other)
		outside := filepath.Join(other, "o.png")
		if err := os.WriteFile(outside, []byte("o"), 0o600); err != nil {
			t.Fatal(err)
		}
		big := filepath.Join(other, "big.png")
		if err := os.WriteFile(big, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(big, shellImageMost+1); err != nil {
			t.Fatal(err)
		}
		files := shellProject{dir}
		for _, path := range []string{outside, "~/o.png"} {
			if data, err := files.ReadPath(path); err != nil || string(data) != "o" {
				t.Errorf("%s: read %q, %v", path, data, err)
			}
		}
		refused := map[string]string{
			filepath.Join(dir, ".env"):        "shell.image.keys",
			filepath.Join(dir, ".ssh/config"): "shell.image.keys",
			other:                             "shell.image.outside",
			"o.png":                           "shell.image.outside",
			`\\servidor\c\o.png`:              "shell.image.outside",
			big:                               "shell.image.too_heavy",
		}
		// without the right to make links, as on Windows, there is none to try
		if os.Symlink(filepath.Join(dir, "id.key"), filepath.Join(other, "keys.png")) == nil {
			refused[filepath.Join(other, "keys.png")] = "shell.image.keys"
		}
		for path, key := range refused {
			data, err := files.ReadPath(path)
			var fault *words.Fault
			if data != nil || !errors.As(err, &fault) || fault.Key != key {
				t.Errorf("%s: read %q, %v; want %s", path, data, err, key)
			}
		}
		if data, err := files.ReadPath(filepath.Join(other, "no.png")); data != nil || err == nil {
			t.Errorf("one that is not there: %q, %v", data, err)
		}
	})

	t.Run("one is read only from inside the folder and without keys", func(t *testing.T) {
		dir, other := project(t), t.TempDir()
		outside := filepath.Join(other, "o.png")
		if err := os.WriteFile(outside, []byte("o"), 0o600); err != nil {
			t.Fatal(err)
		}
		big := filepath.Join(dir, "big.png")
		if err := os.WriteFile(big, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(big, shellImageMost+1); err != nil {
			t.Fatal(err)
		}
		up, err := filepath.Rel(dir, outside)
		if err != nil {
			t.Fatal(err)
		}
		refused := map[string]string{
			".env": "shell.image.keys", "id.key": "shell.image.keys", ".ssh/config": "shell.image.keys",
			filepath.ToSlash(up): "shell.image.outside", filepath.ToSlash(outside): "shell.image.outside",
			"src": "shell.image.outside", "big.png": "shell.image.too_heavy",
		}
		// without the right to make links, as on Windows, there is none to try
		if os.Symlink(".env", filepath.Join(dir, "keys.png")) == nil {
			refused["keys.png"] = "shell.image.keys"
		}
		if os.Symlink(outside, filepath.Join(dir, "out.png")) == nil {
			refused["out.png"] = "shell.image.outside"
		}
		if runtime.GOOS == "windows" {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "junction"), other).CombinedOutput(); err != nil {
				t.Fatalf("mklink: %v %s", err, out)
			}
			refused["junction/o.png"] = "shell.image.outside"
		}
		files := shellProject{dir}
		if data, err := files.Read("src/b.go"); err != nil || string(data) != "x" {
			t.Fatalf("read %q, %v", data, err)
		}
		for name, key := range refused {
			data, err := files.Read(name)
			var fault *words.Fault
			if data != nil || !errors.As(err, &fault) || fault.Key != key {
				t.Errorf("%s: read %q, %v; want %s", name, data, err, key)
			}
		}
	})
}
