package pi

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPaths(t *testing.T) {
	dir := t.TempDir()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("as Pi takes it", func(t *testing.T) {
		at := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
		tests := map[string]string{
			"a.go":                      at("a.go"),
			"@a.go":                     at("a.go"),
			"sub/../a.go":               at("a.go"),
			"una\u00a0dos\u202ftres.go": at("una dos tres.go"),
			"~":                         home,
			"~/a.go":                    filepath.Join(home, "a.go"),
			"@~/a.go":                   filepath.Join(home, "a.go"),
			"~otro":                     at("~otro"),
			at("abs.go"):                at("abs.go"),
		}
		if runtime.GOOS == "windows" {
			vol := filepath.VolumeName(dir)
			tests[`~\a.go`] = filepath.Join(home, "a.go")
			tests["/c/x/a.go"] = `C:\x\a.go`
			tests["/mnt/d/a.go"] = `D:\a.go`
			tests["/cygdrive/c"] = `C:\`
			tests[`\x\a.go`] = vol + `\x\a.go`
			tests["/tmp/a.go"] = vol + `\tmp\a.go`
			tests[vol+"a.go"] = at("a.go")
			tests["file:///C:/x/a%20b.go"] = `C:\x\a b.go`
		} else {
			tests["file:///x/a%20b.go"] = "/x/a b.go"
			tests["file://localhost/x/a.go"] = "/x/a.go"
		}
		for raw, want := range tests {
			if got, err := piPath(dir, raw); err != nil || got != want {
				t.Errorf("piPath(%q) = %q, %v, want %q", raw, got, err, want)
			}
		}
		for _, raw := range []string{"", "file:///x/a%2fb", "file:///x/a b"} {
			if got, err := piPath(dir, raw); err == nil {
				t.Errorf("piPath(%q) = %q, want an error", raw, got)
			}
		}
	})

	t.Run("the real file", func(t *testing.T) {
		root, err := realFile(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		at := func(p ...string) string { return filepath.Join(append([]string{root}, p...)...) }
		if err := os.MkdirAll(at("real", "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		linkDir(t, at("real"), at("atajo"))
		linkDir(t, at("atajo", "sub"), at("doble"))
		linkDir(t, at("no", "existe"), at("roto"))
		linkDir(t, at("b"), at("a"))
		linkDir(t, at("a"), at("b"))
		for path, want := range map[string]string{
			at("real", "sub"):       at("real", "sub"),
			at("nuevo", "a.go"):     at("nuevo", "a.go"),
			at("atajo", "nuevo.go"): at("real", "nuevo.go"),
			at("doble", "a.go"):     at("real", "sub", "a.go"),
			at("roto"):              at("no", "existe"),
			at("roto", "a.go"):      at("no", "existe", "a.go"),
		} {
			if got, err := realFile(path); err != nil || got != want {
				t.Errorf("realFile(%q) = %q, %v, want %q", path, got, err, want)
			}
		}
		if got, err := realFile(at("a", "x")); err == nil {
			t.Errorf("a cycle resolves to %q", got)
		}
	})

	t.Run("a relative link to a file", func(t *testing.T) {
		root, err := realFile(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(root, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		linkFile(t, filepath.Join("..", "a.go"), filepath.Join(root, "sub", "enlace"))
		want := filepath.Join(root, "a.go")
		if got, err := realFile(filepath.Join(root, "sub", "enlace")); err != nil || got != want {
			t.Errorf("realFile = %q, %v, want %q", got, err, want)
		}
	})
}
