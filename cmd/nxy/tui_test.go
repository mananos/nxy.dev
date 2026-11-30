package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mananos/nxy.dev/v2/internal/tui"
)

func TestTuiDump(t *testing.T) {
	for _, tg := range tui.DumpTargets() {
		for _, w := range []int{80, 120, 200} {
			t.Run(fmt.Sprintf("%s/%d", tg.ID, w), func(t *testing.T) {
				var out, errb bytes.Buffer
				args := []string{"tui", "--demo", "--dump", tg.ID, "--width", fmt.Sprint(w), "--plain", "--icons", "unicode"}
				if tg.Key != "" {
					args = append(args, "--feature", tg.Key)
				}
				code := run(args, strings.NewReader(""), &out, &errb)
				if code != 0 {
					t.Fatalf("exit %d: %s", code, errb.String())
				}
				if strings.Contains(out.String(), "\x1b") {
					t.Fatalf("ESC in plain output")
				}
				lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
				for i, l := range lines {
					if n := ansi.StringWidth(l); n > w {
						t.Fatalf("line %d is %d cells, width %d: %q", i+1, n, w, l)
					}
				}
				if w == 200 {
					// the content takes the whole width, aligned with the bars: it starts
					// near the left edge, never centered
					near := false
					for _, l := range lines[1 : len(lines)-1] {
						if strings.TrimSpace(l) != "" && len(l)-len(strings.TrimLeft(l, " ")) <= 3 {
							near = true
						}
					}
					if !near && tg.ID != "decision" {
						t.Fatalf("no line of the body starts near the left edge")
					}
				}
			})
		}
	}
}

func TestTuiDumpUnknown(t *testing.T) {
	var out, errb bytes.Buffer
	code := run([]string{"tui", "--demo", "--dump", "nope"}, strings.NewReader(""), &out, &errb)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	for _, tg := range tui.DumpTargets() {
		if !strings.Contains(errb.String(), tg.ID) {
			t.Errorf("stderr does not list %q: %s", tg.ID, errb.String())
		}
	}
}

// the dump without --demo reads the real db: an empty one still draws every section
func TestTuiSelfArgv(t *testing.T) {
	got, err := selfArgv([]string{"nxy", "mem", "rm", "K3"})
	if err != nil || strings.Join(got, " ") != "mem rm K3" {
		t.Fatalf("selfArgv = %v, %v", got, err)
	}
	for _, bad := range [][]string{nil, {}, {"rm", "-rf", "x"}, {"/usr/bin/nxy", "mem"}} {
		if _, err := selfArgv(bad); err == nil {
			t.Errorf("selfArgv(%v) should fail", bad)
		}
	}
}

func TestTuiWhere(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	old := nxyOnPath
	t.Cleanup(func() { nxyOnPath = old })

	nxyOnPath = func() string { return "" }
	var out, errb bytes.Buffer
	if code := run([]string{"tui", "where"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(home, "bin", "nxy.cmd")); err != nil {
		t.Errorf("shim not ensured: %v", err)
	}
	shim := filepath.ToSlash(filepath.Join(home, "bin", "nxy.cmd"))
	for _, want := range []string{"& \"" + shim + "\" tui", "sh \"" + shim + "\" tui", "nxy en el PATH"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("without nxy in the PATH, lacks %q:\n%s", want, out.String())
		}
	}

	nxyOnPath = func() string { return "/x/nxy" }
	out.Reset()
	if code := run([]string{"tui", "where"}, strings.NewReader(""), &out, &errb); code != 0 || !strings.Contains(out.String(), "  nxy tui") || strings.Contains(out.String(), "PowerShell") {
		t.Fatalf("with nxy in the PATH (%d):\n%s", code, out.String())
	}
}

func TestNxyOnPathSkipsPluginBin(t *testing.T) {
	root := t.TempDir()
	goos, name := runtime.GOOS, "nxy"
	if goos == "windows" {
		name = "nxy.exe"
	}
	mk := func(dir string) string {
		d := filepath.Join(root, filepath.FromSlash(dir))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, name), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	plugin := mk(".claude/plugins/x/bin")
	other := mk("pluginroot/bin")
	user := mk("user/bin")
	sep := string(os.PathListSeparator)

	if got := lookNxy(plugin, "", "", goos); got != "" {
		t.Errorf("plugin bin only: got %q", got)
	}
	if got := lookNxy(other, "", filepath.Join(root, "pluginroot"), goos); got != "" {
		t.Errorf("CLAUDE_PLUGIN_ROOT/bin only: got %q", got)
	}
	want := filepath.Join(user, name)
	if got := lookNxy(plugin+sep+other+sep+user, "", filepath.Join(root, "pluginroot"), goos); got != want {
		t.Errorf("with a user dir: got %q, want %q", got, want)
	}
}

func TestTuiRealDump(t *testing.T) {
	t.Setenv("NXY_HOME", t.TempDir())
	for _, target := range []string{"inicio", "memoria", "gasto", "config"} {
		var out, errb bytes.Buffer
		args := []string{"tui", "--dump", target, "--plain", "--icons", "unicode", "--cwd", t.TempDir()}
		if code := run(args, strings.NewReader(""), &out, &errb); code != 0 {
			t.Fatalf("%s: exit %d: %s", target, code, errb.String())
		}
		if strings.TrimSpace(out.String()) == "" {
			t.Errorf("%s: empty dump", target)
		}
	}
}

func TestTuiSplitArgv(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	dir := "/my proj;x"
	cases := []struct {
		name   string
		goos   string
		env    map[string]string
		launch []string
		want   []string
	}{
		{"wt windows", "windows", map[string]string{"WT_SESSION": "x"},
			[]string{"cmd", "/c", `C:\Users\A B\.nxy\bin\nxy.cmd`, "tui"},
			[]string{"wt", "-w", "0", "sp", "-V", "-d", `/my proj\;x`, "cmd", "/c", `C:\Users\A B\.nxy\bin\nxy.cmd`, "tui"}},
		{"wt linux falls back", "linux", map[string]string{"WT_SESSION": "x"}, []string{"sh", "/a b/nxy.cmd", "tui"}, nil},
		{"tmux linux", "linux", map[string]string{"TMUX": "/tmp/t,1,0"},
			[]string{"sh", "/home/a b/.nxy/bin/nxy.cmd", "tui"},
			[]string{"tmux", "split-window", "-h", "-c", dir, "sh", "/home/a b/.nxy/bin/nxy.cmd", "tui"}},
		{"tmux windows", "windows", map[string]string{"TMUX": "x"},
			[]string{"cmd", "/c", `C:\a b\nxy.cmd`, "tui"},
			[]string{"tmux", "split-window", "-h", "-c", dir, "cmd", "/c", `C:\a b\nxy.cmd`, "tui"}},
		{"wezterm linux", "linux", map[string]string{"WEZTERM_PANE": "3"},
			[]string{"sh", "/a b/nxy.cmd", "tui"},
			[]string{"wezterm", "cli", "split-pane", "--right", "--cwd", dir, "--", "sh", "/a b/nxy.cmd", "tui"}},
		{"wezterm windows", "windows", map[string]string{"WEZTERM_PANE": "3"},
			[]string{"cmd", "/c", `C:\a b\nxy.cmd`, "tui"},
			[]string{"wezterm", "cli", "split-pane", "--right", "--cwd", dir, "--", "cmd", "/c", `C:\a b\nxy.cmd`, "tui"}},
		{"tmux beats wezterm and wt", "windows", map[string]string{"TMUX": "x", "WEZTERM_PANE": "1", "WT_SESSION": "y"},
			[]string{"l"}, []string{"tmux", "split-window", "-h", "-c", dir, "l"}},
		{"wezterm beats wt", "windows", map[string]string{"WEZTERM_PANE": "1", "WT_SESSION": "y"},
			[]string{"l"}, []string{"wezterm", "cli", "split-pane", "--right", "--cwd", dir, "--", "l"}},
		{"other", "linux", map[string]string{}, []string{"l"}, nil},
	}
	for _, c := range cases {
		got := splitArgv(c.goos, env(c.env), c.launch, dir)
		if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTuiSplitLauncher(t *testing.T) {
	win := splitLauncher("windows", `C:\Users\A B\.nxy\bin\nxy.cmd`)
	if strings.Join(win, "\x00") != strings.Join([]string{"cmd", "/c", `C:\Users\A B\.nxy\bin\nxy.cmd`, "tui"}, "\x00") {
		t.Errorf("windows: %q", win)
	}
	for _, goos := range []string{"linux", "darwin"} {
		got := splitLauncher(goos, "/home/a b/.nxy/bin/nxy.cmd")
		if strings.Join(got, "\x00") != "sh\x00/home/a b/.nxy/bin/nxy.cmd\x00tui" {
			t.Errorf("%s: %q", goos, got)
		}
	}
}

func TestTuiSplitLauncherRunsShim(t *testing.T) {
	root := filepath.Join(t.TempDir(), "dir con espacios")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NXY_HOME", root)
	if err := ensureStableShim(root); err != nil {
		t.Fatal(err)
	}
	shim := stableShimPath(root)
	outFile := filepath.Join(root, "args.txt")
	var fake, script string
	if runtime.GOOS == "windows" {
		fake = filepath.Join(root, "fake nxy.cmd")
		script = "@echo off\r\necho %*> \"" + outFile + "\"\r\n"
	} else {
		fake = filepath.Join(root, "fake nxy")
		script = "#!/bin/sh\necho \"$@\" > '" + outFile + "'\n"
	}
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NXY_BIN", fake)
	argv := splitLauncher(runtime.GOOS, shim)
	out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%q: %v: %s", argv, err, out)
	}
	got, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("the fake binary did not run: %v (%s)", err, out)
	}
	if strings.TrimSpace(string(got)) != "tui" {
		t.Errorf("args = %q, want tui", got)
	}
}

func TestTuiSplitUsesShimEvenWithNxyOnPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	for _, k := range []string{"WT_SESSION", "WEZTERM_PANE"} {
		t.Setenv(k, "")
	}
	t.Setenv("TMUX", "x")
	old := nxyOnPath
	t.Cleanup(func() { nxyOnPath = old })
	nxyOnPath = func() string { return "/x/nxy" }
	var got []string
	var out, errb bytes.Buffer
	if code := tuiSplit(&out, &errb, func(a []string) error { got = a; return nil }); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	shim := filepath.Join(home, "bin", "nxy.cmd")
	want := []string{"sh", shim, "tui"}
	if runtime.GOOS == "windows" {
		want = []string{"cmd", "/c", shim, "tui"}
	}
	if len(got) < len(want) || strings.Join(got[len(got)-len(want):], "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv %q does not end with %q", got, want)
	}
}

func TestTuiSplitRelativeNxyHomeBecomesAbsolute(t *testing.T) {
	tmp := t.TempDir()
	t.Chdir(tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "rel", "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NXY_HOME", filepath.Join("rel", "dir"))
	for _, k := range []string{"WT_SESSION", "WEZTERM_PANE"} {
		t.Setenv(k, "")
	}
	t.Setenv("TMUX", "x")
	var got []string
	var out, errb bytes.Buffer
	if code := tuiSplit(&out, &errb, func(a []string) error { got = a; return nil }); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	if len(got) < 2 {
		t.Fatalf("argv %q too short", got)
	}
	shim := got[len(got)-2]
	if !filepath.IsAbs(shim) {
		t.Errorf("shim path %q is not absolute", shim)
	}
	if !strings.HasSuffix(shim, filepath.Join("rel", "dir", "bin", "nxy.cmd")) {
		t.Errorf("shim path %q does not point into NXY_HOME", shim)
	}
}

func TestTuiSplitFallbackPrintsWhere(t *testing.T) {
	t.Setenv("NXY_HOME", t.TempDir())
	for _, k := range []string{"WT_SESSION", "TMUX", "WEZTERM_PANE"} {
		t.Setenv(k, "")
	}
	if runtime.GOOS != "windows" {
		t.Setenv("WT_SESSION", "x")
	}
	var out, errb bytes.Buffer
	ran := false
	code := tuiSplit(&out, &errb, func([]string) error { ran = true; return nil })
	if code != 0 || ran {
		t.Fatalf("code %d ran %v: %s", code, ran, errb.String())
	}
	if !strings.Contains(out.String(), "Pegá en una terminal") {
		t.Fatalf("no where text: %q", out.String())
	}
}
