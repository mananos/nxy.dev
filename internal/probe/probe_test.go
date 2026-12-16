package probe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

func TestCommands(t *testing.T) {
	cases := []struct {
		accept string
		want   []string
	}{
		{"go test ./... && grep -q x f", []string{"go", "grep"}},
		{"FOO=1 BAR=2 npm test; cd sub && make", []string{"npm", "make"}},
		{"./run.sh || bin/tool x | wc -l", []string{"wc"}},
		{`.\run.bat && echo "a && b; c"`, []string{"echo"}},
		{"$(which go) test && (cd x; ls) && echo `date`", nil},
		{"docker compose up -d && docker ps", []string{"docker compose", "docker"}},
		{"go test && go vet", []string{"go"}},
		{"docker run \\\n  alpine ls", []string{"docker"}},
		{"docker run \\\r\n  alpine ls", []string{"docker"}},
	}
	for _, c := range cases {
		if got := Commands(c.accept); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Commands(%q) = %q, want %q", c.accept, got, c.want)
		}
	}
}

func TestPluginProbe(t *testing.T) {
	var script string
	run := func(ctx context.Context, dir, cmd string) (int, string, error) {
		script = cmd
		return 0, "MISS:docker compose:docker-compose\n", nil
	}
	miss, err := check(context.Background(), t.TempDir(), "sh", []string{"docker compose up"}, run)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "docker compose version") {
		t.Errorf("script lacks plugin probe: %s", script)
	}
	want := []Miss{{Cmd: "docker compose", Alt: "docker-compose"}}
	if !reflect.DeepEqual(miss, want) {
		t.Fatalf("miss = %v, want %v", miss, want)
	}
	if got := miss[0].String(); got != "falta docker compose; hay docker-compose" {
		t.Errorf("String = %q", got)
	}
	if got := (Miss{Cmd: "foo"}).String(); got != "falta foo" {
		t.Errorf("String = %q", got)
	}
}

func TestScriptCmd(t *testing.T) {
	s := Script("cmd", []string{"docker compose", "git", "echo"})
	for _, w := range []string{"docker compose version >nul", "docker-compose version >nul 2>nul && echo MISS:docker compose:docker-compose", "where git", "MISS:docker:docker-compose"} {
		if !strings.Contains(s, w) {
			t.Errorf("cmd script lacks %q: %s", w, s)
		}
	}
	if strings.Contains(s, "where echo") {
		t.Errorf("builtin probed: %s", s)
	}
}

func TestScriptShAlt(t *testing.T) {
	if platform.ShellKind(runtime.GOOS, exec.LookPath) != "sh" {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker-compose"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	miss, err := Check(context.Background(), dir, []string{"docker compose up"})
	if err != nil {
		t.Fatal(err)
	}
	if len(miss) != 1 || miss[0].Alt != "docker-compose" {
		t.Fatalf("miss = %v", miss)
	}
}

func TestProbeInAcceptShell(t *testing.T) {
	if platform.ShellKind(runtime.GOOS, exec.LookPath) != "sh" {
		t.Skip("no sh")
	}
	miss, err := Check(context.Background(), t.TempDir(), []string{"grep -q x /dev/null && nxy_inventado_zz --v"})
	if err != nil {
		t.Fatal(err)
	}
	if len(miss) != 1 || miss[0].Cmd != "nxy_inventado_zz" {
		t.Fatalf("miss = %v", miss)
	}
}
