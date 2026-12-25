package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestShellPathPlan(t *testing.T) {
	t.Run("windows", func(t *testing.T) {
		dir := `C:\Users\o'neil x\.nxy\shell\bin`
		for _, remove := range []bool{false, true} {
			p := ShellPathPlan(ShellPathOpts{Platform: "win32", Dir: dir, Home: `C:\Users\o'neil x`, Remove: remove})
			if p.Tool != "path" || len(p.Steps) != 1 || p.Steps[0].File != "powershell" || len(p.Steps[0].Args) != 3 {
				t.Fatalf("plan = %+v", p)
			}
			cmd := p.Steps[0].Args[2]
			for _, want := range []string{"DoNotExpandEnvironmentNames", "ExpandString", "SetEnvironmentVariable", psq(dir)} {
				if !strings.Contains(cmd, want) {
					t.Errorf("command lacks %q: %s", want, cmd)
				}
			}
			// the folder goes first, and only when it is not being removed
			if first := strings.Contains(cmd, "@($d)+$r"); first == remove {
				t.Errorf("remove=%v: %s", remove, cmd)
			}
		}
	})

	t.Run("profiles", func(t *testing.T) {
		sh, err := exec.LookPath("sh")
		if err != nil {
			t.Skip("no sh")
		}
		home := filepath.Join(t.TempDir(), "us er's")
		dir := filepath.ToSlash(filepath.Join(home, ".nxy", "shell", "bin"))
		read := func(name string) string {
			b, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(name)))
			if err != nil {
				return ""
			}
			return string(b)
		}
		write := func(name, content string) {
			t.Helper()
			path := filepath.Join(home, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		run := func(remove bool) {
			t.Helper()
			p := ShellPathPlan(ShellPathOpts{Platform: "linux", Dir: dir, Home: filepath.ToSlash(home), Remove: remove})
			if len(p.Steps) != 1 || p.Steps[0].File != "sh" {
				t.Fatalf("plan = %+v", p)
			}
			if out, err := exec.Command(sh, p.Steps[0].Args...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		const plugin = `export PATH="$HOME/.local/bin:$PATH"` // without a newline at the end
		const local = "#!/bin/sh\nexec sh plugin \"$@\"\n"
		write(".profile", plugin)
		write(".bash_profile", "a=1\n")
		write(".local/bin/nxy", local)

		run(false)
		run(false)
		const fish = ".config/fish/conf.d/nxy-shell.fish"
		for _, name := range []string{".profile", ".bash_profile", ".bashrc", ".zshrc", fish} {
			got := read(name)
			if strings.Count(got, "# nxy shell\n") != 1 || !strings.Contains(got, "shell/bin") {
				t.Errorf("%s = %q", name, got)
			}
		}
		if !strings.HasPrefix(read(".profile"), plugin+"\n") || read(".local/bin/nxy") != local {
			t.Errorf("the entry of the plugin changed: %q %q", read(".profile"), read(".local/bin/nxy"))
		}
		if _, err := os.Stat(filepath.Join(home, ".bash_login")); err == nil {
			t.Error("made a .bash_login, which would hide .profile")
		}
		if runtime.GOOS != "windows" { // there a path has a colon
			out, err := exec.Command(sh, "-c", `. "$1"; printf %s "${PATH%%:*}"`, "sh", filepath.Join(home, ".profile")).Output()
			if err != nil || string(out) != dir {
				t.Errorf("first of the PATH: %q (%v), want %q", out, err, dir)
			}
		}

		run(true)
		if read(".profile") != plugin+"\n" || read(".bash_profile") != "a=1\n" {
			t.Errorf("after removing: %q %q", read(".profile"), read(".bash_profile"))
		}
		for _, name := range []string{".bashrc", ".zshrc", fish} {
			if _, err := os.Stat(filepath.Join(home, filepath.FromSlash(name))); err == nil {
				t.Errorf("%s was left: %q", name, read(name))
			}
		}
	})
}
