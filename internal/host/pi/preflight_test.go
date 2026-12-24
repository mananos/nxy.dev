package pi

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestPreflight(t *testing.T) {
	const engines = `{"version":"1.10.0","engines":{"node":">=22.19.0"}}`
	setup := func(t *testing.T, packageJSON, node string) {
		t.Helper()
		dir := t.TempDir()
		if packageJSON != "" {
			dir, _ = npmDir(t, packageJSON)
		}
		t.Setenv("NXY_PI", "")
		t.Setenv("PATH", dir)
		lookPath = func(name string) (string, error) {
			if name != "node" {
				return exec.LookPath(name)
			}
			if node == "" {
				return "", exec.ErrNotFound
			}
			return "node", nil
		}
		nodeVersion = func(string) (string, error) { return node, nil }
		old := realNodeVersion
		t.Cleanup(func() { lookPath, nodeVersion = exec.LookPath, old })
	}
	// says checks that the text tells what is missing and what to run, and
	// names no provider.
	says := func(t *testing.T, err error, want error, words ...string) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("err = %v, want %v", err, want)
		}
		for _, w := range words {
			if !strings.Contains(es.Error(err), w) {
				t.Errorf("err = %q, want it to say %q", err, w)
			}
		}
		for _, name := range []string{"claude", "anthropic", "openai", "gemini", "google"} {
			if strings.Contains(strings.ToLower(es.Error(err)), name) {
				t.Errorf("err = %q names %q", err, name)
			}
		}
	}

	for _, c := range []struct {
		name, packageJSON, node string
		want                    error
		says                    []string
	}{
		{"no Pi", "", "v22.19.0", ErrNoPi, []string{"npm i -g @earendil-works/pi-coding-agent"}},
		{"old Pi", pkgJSON("1.9.9"), "v22.19.0", ErrOldPi, []string{"1.9.9", "npm i -g @earendil-works/pi-coding-agent@latest"}},
		{"no node", engines, "", ErrNoNode, []string{"https://nodejs.org", "node --version"}},
		{"old node", engines, "v20.11.1", ErrOldNode, []string{"20.11.1", "22.19.0", "https://nodejs.org"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, c.packageJSON, c.node)
			_, err := Open(Options{Dir: t.TempDir(), Words: es})
			says(t, err, c.want, c.says...)
		})
	}

	t.Run("neither Pi nor node: both are said", func(t *testing.T) {
		setup(t, "", "")
		_, err := Open(Options{Dir: t.TempDir(), Words: es})
		says(t, err, ErrNoPi, "npm i -g")
		says(t, err, ErrNoNode, "https://nodejs.org")
	})

	t.Run("a node that is new enough", func(t *testing.T) {
		for _, v := range []string{"v22.19.0", "v26.15.0"} {
			setup(t, engines, v)
			if _, err := Locate(); err != nil {
				t.Errorf("%s: %v", v, err)
			}
		}
	})

	t.Run("no permissions", func(t *testing.T) {
		says(t, noPermissions(errors.New("no cargó")), ErrNoPermissions, "no cargó", "npm i -g @earendil-works/pi-coding-agent@latest")
	})

	t.Run("no session file", func(t *testing.T) {
		_, err := Open(Options{Dir: t.TempDir(), Words: es, Session: "no-esta.jsonl"})
		says(t, err, ErrNoSession, "no-esta.jsonl", "nxy shell --resume")
	})

	t.Run("no reply", func(t *testing.T) {
		c := open(t, Options{timeout: 2 * time.Second})
		says(t, c.s.Send("mudo"), ErrNoReply, "salí con /exit", "nxy shell --continue")
	})

	t.Run("no provider", func(t *testing.T) {
		c := open(t, Options{Env: []string{fakeModeVar + "=sin modelos"}})
		says(t, c.s.Preflight(), ErrNoProvider, "pi auth login <proveedor>")
	})

	t.Run("with a provider", func(t *testing.T) {
		if err := open(t, Options{}).s.Preflight(); err != nil {
			t.Fatal(err)
		}
	})
}
