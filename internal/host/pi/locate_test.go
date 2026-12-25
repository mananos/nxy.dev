package pi

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/kit"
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
		t.Setenv("NXY_HOME", t.TempDir())
		lookPath = func(name string) (string, error) {
			if name == "node" {
				return node, nil
			}
			return exec.LookPath(name)
		}
		t.Cleanup(func() { lookPath = exec.LookPath })
	}
	// noNode is a PATH without node.
	noNode := func() {
		lookPath = func(name string) (string, error) {
			if name == "node" {
				return "", exec.ErrNotFound
			}
			return exec.LookPath(name)
		}
	}
	// versions swaps node --version and counts the times it was run.
	versions := func(t *testing.T, v string) *int {
		runs := 0
		nodeVersion = func(string) (string, error) { runs++; return v, nil }
		t.Cleanup(func() { nodeVersion = realNodeVersion })
		return &runs
	}
	tools := func(t *testing.T) string {
		t.Helper()
		dir, err := ToolsDir()
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	ownPi := func(t *testing.T, v, packageJSON string) string {
		t.Helper()
		return writePackage(t, filepath.Join(tools(t), "pi", v), packageJSON)
	}
	ownNode := func(t *testing.T, v string) string {
		t.Helper()
		exe := filepath.Join(tools(t), "node", v, "bin", "node")
		if runtime.GOOS == "windows" {
			exe = filepath.Join(tools(t), "node", v, "node.exe")
		}
		writeFile(t, exe, "node")
		return exe
	}
	locate := func(t *testing.T) Install {
		t.Helper()
		got, err := Locate()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	engines := func(v string) string {
		return `{"version":"` + v + `","engines":{"node":">=22.19.0"}}`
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

	t.Run("what is pinned", func(t *testing.T) {
		if TestedVersion != "1.11.0" || MinVersion != "1.10.0" {
			t.Fatal(TestedVersion, MinVersion)
		}
		t.Setenv("NXY_HOME", t.TempDir())
		if want := filepath.Join(os.Getenv("NXY_HOME"), "shell", "tools"); tools(t) != want {
			t.Fatalf("tools = %s, want %s", tools(t), want)
		}
	})
	t.Run("the person's wins over nxy's", func(t *testing.T) {
		dir, cli := npmDir(t, pkgJSON("1.11.0"))
		setup(t, "", dir)
		ownPi(t, "1.11.0", pkgJSON("1.11.0"))
		ownNode(t, kit.NodeVersion)
		got := locate(t)
		sameFile(t, got.CLI, cli)
		if got.OwnPi || got.OwnNode || got.Older || got.Node != node {
			t.Fatalf("got %+v", got)
		}
	})
	for name, onPath := range map[string]string{"absent": "", "old": "1.9.9"} {
		t.Run("an "+name+" Pi is replaced by the highest whole copy", func(t *testing.T) {
			dir := t.TempDir()
			if onPath != "" {
				dir, _ = npmDir(t, pkgJSON(onPath))
			}
			setup(t, "", dir)
			ownPi(t, "1.10.0", pkgJSON("1.10.0"))
			cli := ownPi(t, "1.11.0", pkgJSON("1.11.0"))
			// one without its cli.js, and one with another version inside
			if err := os.Remove(ownPi(t, "1.12.0", pkgJSON("1.12.0"))); err != nil {
				t.Fatal(err)
			}
			ownPi(t, "1.13.0", pkgJSON("1.10.0"))
			got := locate(t)
			sameFile(t, got.CLI, cli)
			if !got.OwnPi || got.Version != "1.11.0" || got.Older {
				t.Fatalf("got %+v", got)
			}
		})
	}
	t.Run("an incomplete copy does not count", func(t *testing.T) {
		setup(t, "", t.TempDir())
		if err := os.Remove(ownPi(t, "1.11.0", pkgJSON("1.11.0"))); err != nil {
			t.Fatal(err)
		}
		fails(t, ErrNoPi)
		dir, _ := npmDir(t, pkgJSON("1.9.9"))
		t.Setenv("PATH", dir)
		fails(t, ErrOldPi, "1.9.9")
	})
	t.Run("a broken or old NXY_PI is not replaced", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "cli.js")
		setup(t, missing, "")
		ownPi(t, "1.11.0", pkgJSON("1.11.0"))
		fails(t, ErrNoPi, missing)
		t.Setenv("NXY_PI", writePackage(t, t.TempDir(), pkgJSON("1.9.9")))
		fails(t, ErrOldPi, "1.9.9")
	})
	t.Run("one below the tested one is said", func(t *testing.T) {
		dir, _ := npmDir(t, pkgJSON("1.10.0"))
		setup(t, "", dir)
		if got := locate(t); !got.Older || got.OwnPi {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("without a node, nxy's", func(t *testing.T) {
		dir, _ := npmDir(t, engines("1.11.0"))
		setup(t, "", dir)
		noNode()
		runs := versions(t, "v1.0.0")
		ownNode(t, "22.19.0")
		exe := ownNode(t, kit.NodeVersion)
		if err := os.MkdirAll(filepath.Join(tools(t), "node", "25.0.0"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := locate(t); !got.OwnNode || got.Node != exe || *runs != 0 {
			t.Fatalf("got %+v, %d runs", got, *runs)
		}
	})
	t.Run("an old node, nxy's", func(t *testing.T) {
		dir, _ := npmDir(t, engines("1.11.0"))
		setup(t, "", dir)
		runs := versions(t, "v20.11.1")
		exe := ownNode(t, kit.NodeVersion)
		if got := locate(t); !got.OwnNode || got.Node != exe || *runs != 1 {
			t.Fatalf("got %+v, %d runs", got, *runs)
		}
	})
	t.Run("a copy of node that is old or incomplete does not count", func(t *testing.T) {
		dir, _ := npmDir(t, engines("1.11.0"))
		setup(t, "", dir)
		noNode()
		ownNode(t, "20.11.1")
		if err := os.MkdirAll(filepath.Join(tools(t), "node", kit.NodeVersion), 0o755); err != nil {
			t.Fatal(err)
		}
		fails(t, ErrNoNode)
	})
	t.Run("without Pi, nxy's node is not said to be missing", func(t *testing.T) {
		setup(t, "", t.TempDir())
		noNode()
		ownNode(t, kit.NodeVersion)
		if _, err := Missing(); !errors.Is(err, ErrNoPi) || errors.Is(err, ErrNoNode) {
			t.Fatal(err)
		}
	})
	t.Run("nothing is there", func(t *testing.T) {
		setup(t, "", t.TempDir())
		noNode()
		got, err := Missing()
		if !errors.Is(err, ErrNoPi) || !errors.Is(err, ErrNoNode) ||
			!errors.Is(got.Pi.Err, ErrNoPi) || !errors.Is(got.Node.Err, ErrNoNode) ||
			got.Pi.Path != "" || got.Node.Path != "" {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("an old Pi is there, and node", func(t *testing.T) {
		dir, cli := npmDir(t, engines("1.9.9"))
		setup(t, "", dir)
		runs := versions(t, "v22.19.0\n")
		got, err := Missing()
		if !errors.Is(err, ErrOldPi) || !errors.Is(got.Pi.Err, ErrOldPi) || got.Pi.Version != "1.9.9" {
			t.Fatalf("got %+v, %v", got, err)
		}
		sameFile(t, got.Pi.Path, cli)
		if got.Node != (Part{Version: "22.19.0", Path: node}) || *runs != 1 {
			t.Fatalf("node = %+v, %d runs", got.Node, *runs)
		}
	})
	t.Run("an old node is there", func(t *testing.T) {
		dir, _ := npmDir(t, engines("1.11.0"))
		setup(t, "", dir)
		versions(t, "v20.11.1")
		got, err := Missing()
		if !errors.Is(err, ErrOldNode) || got.Pi.Err != nil || !errors.Is(got.Node.Err, ErrOldNode) ||
			got.Node.Version != "20.11.1" || got.Node.Path != node {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("nxy's are there", func(t *testing.T) {
		setup(t, "", t.TempDir())
		noNode()
		cli := ownPi(t, "1.11.0", engines("1.11.0"))
		exe := ownNode(t, kit.NodeVersion)
		got, err := Missing()
		if err != nil || got.Node != (Part{Version: kit.NodeVersion, Path: exe, Own: true}) ||
			!got.Pi.Own || got.Pi.Version != "1.11.0" || got.Pi.Err != nil {
			t.Fatalf("got %+v, %v", got, err)
		}
		sameFile(t, got.Pi.Path, cli)
	})
	t.Run("Open does not look again for what was found", func(t *testing.T) {
		setup(t, "", t.TempDir())
		// the test binary is the fake Pi
		env := []string{fakeVar + "=1", fakeLogVar + "=" + filepath.Join(t.TempDir(), "log")}
		s, err := Open(Options{Dir: t.TempDir(), Env: env, Install: &Install{Node: os.Args[0], CLI: "cli.js"}})
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(s.Ready(), s.Close()); err != nil {
			t.Fatal(err)
		}
	})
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
