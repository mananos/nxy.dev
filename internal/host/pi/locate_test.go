package pi

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// writePackage lays out the Pi package under root/node_modules and returns its cli.js.
func writePackage(t *testing.T, root, packageJSON string) string {
	t.Helper()
	pkg := filepath.Join(root, "node_modules", "@earendil-works", "pi-coding-agent")
	writeFile(t, filepath.Join(pkg, "package.json"), packageJSON)
	cli := filepath.Join(pkg, "dist", "bundle", "cli.js")
	writeFile(t, cli, "#!/usr/bin/env node\n")
	return cli
}

// npmDir mimics a global npm folder on Windows: the shims next to node_modules.
func npmDir(t *testing.T, packageJSON string) (dir, cli string) {
	t.Helper()
	dir = t.TempDir()
	cli = writePackage(t, dir, packageJSON)
	writeFile(t, filepath.Join(dir, "pi"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(dir, "pi.cmd"), "@ECHO off\r\n")
	return dir, cli
}

func pkgJSON(v string) string {
	return `{"name":"@earendil-works/pi-coding-agent","version":"` + v + `"}`
}

func sameFile(t *testing.T, got, want string) {
	t.Helper()
	g, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	w, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(g, w) || !filepath.IsAbs(got) {
		t.Fatalf("cli = %s, want %s", got, want)
	}
}

func TestLocate(t *testing.T) {
	node := filepath.Join(t.TempDir(), "node")
	setup := func(t *testing.T, nxyPi, path string) {
		t.Helper()
		t.Setenv("NXY_PI", nxyPi)
		t.Setenv("PATH", path)
		lookPath = func(name string) (string, error) {
			if name == "node" {
				return node, nil
			}
			return exec.LookPath(name)
		}
		t.Cleanup(func() { lookPath = exec.LookPath })
	}
	found := func(t *testing.T, cli, v string) {
		t.Helper()
		got, err := Locate()
		if err != nil {
			t.Fatal(err)
		}
		sameFile(t, got.CLI, cli)
		if got.Node != node || got.Version != v {
			t.Fatalf("got %+v", got)
		}
		if argv := got.Argv(); len(argv) != 2 || argv[0] != node || argv[1] != got.CLI {
			t.Fatalf("argv = %q", argv)
		}
	}
	fails := func(t *testing.T, want error, says ...string) {
		t.Helper()
		_, err := Locate()
		for _, e := range []error{ErrNoPi, ErrNoNode, ErrOldPi} {
			if errors.Is(err, e) != (e == want) {
				t.Fatalf("err = %v, want only %v", err, want)
			}
		}
		for _, s := range says {
			if !strings.Contains(es.Error(err), s) {
				t.Fatalf("err = %q, want it to say %q", err, s)
			}
		}
	}

	t.Run("NXY_PI with cli.js wins over PATH", func(t *testing.T) {
		onPath, _ := npmDir(t, pkgJSON("1.10.0"))
		cli := writePackage(t, t.TempDir(), pkgJSON("1.11.2"))
		setup(t, cli, onPath)
		found(t, cli, "1.11.2")
	})
	t.Run("NXY_PI with the pi executable", func(t *testing.T) {
		dir, cli := npmDir(t, pkgJSON("1.10.0"))
		name := "pi"
		if runtime.GOOS == "windows" {
			name = "pi.cmd"
		}
		setup(t, filepath.Join(dir, name), "")
		found(t, cli, "1.10.0")
	})
	t.Run("npm layout of Windows on PATH", func(t *testing.T) {
		dir, cli := npmDir(t, pkgJSON("1.10.0"))
		setup(t, "", dir)
		found(t, cli, "1.10.0")
	})
	t.Run("symlink on PATH", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("npm does not symlink on Windows")
		}
		root := t.TempDir()
		cli := writePackage(t, filepath.Join(root, "lib"), pkgJSON("1.10.0"))
		bin := filepath.Join(root, "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(cli, filepath.Join(bin, "pi")); err != nil {
			t.Fatal(err)
		}
		setup(t, "", bin)
		found(t, cli, "1.10.0")
	})
	t.Run("no pi on PATH", func(t *testing.T) {
		setup(t, "", t.TempDir())
		fails(t, ErrNoPi, "NXY_PI")
	})
	t.Run("NXY_PI pointing nowhere does not fall back to PATH", func(t *testing.T) {
		onPath, _ := npmDir(t, pkgJSON("1.10.0"))
		missing := filepath.Join(t.TempDir(), "cli.js")
		setup(t, missing, onPath)
		fails(t, ErrNoPi, missing)
	})
	t.Run("a pi that leads to no cli.js", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pi"), "#!/bin/sh\n")
		writeFile(t, filepath.Join(dir, "pi.cmd"), "@ECHO off\r\n")
		setup(t, "", dir)
		fails(t, ErrNoPi, "cli.js")
	})
	t.Run("old version", func(t *testing.T) {
		dir, _ := npmDir(t, pkgJSON("1.9.9"))
		setup(t, "", dir)
		fails(t, ErrOldPi, "1.9.9", MinVersion)
	})
	t.Run("unreadable package.json", func(t *testing.T) {
		for _, content := range []string{"{", "{}"} {
			dir, _ := npmDir(t, content)
			setup(t, "", dir)
			fails(t, ErrNoPi, "package.json")
		}
	})
	t.Run("no node", func(t *testing.T) {
		dir, _ := npmDir(t, pkgJSON("1.10.0"))
		setup(t, "", dir)
		lookPath = func(name string) (string, error) {
			if name == "node" {
				return "", exec.ErrNotFound
			}
			return exec.LookPath(name)
		}
		fails(t, ErrNoNode, "node")
	})
}
