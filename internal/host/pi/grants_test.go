package pi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// linkFile makes a link to a file, or skips: Windows may not let one be made.
func linkFile(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("no links to files here: %v", err)
		}
		t.Fatal(err)
	}
}

// linkDir makes a link to a folder, that need not exist: a junction where
// Windows does not let a link be made.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		err = exec.Command("cmd", "/c", "mklink", "/J", link, target).Run()
	}
	if err != nil {
		t.Fatal(err)
	}
}

func pathInput(path string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"path": path})
	return b
}

func grant(g *grants, tool string, input json.RawMessage) { g.add(g.reach(tool, input)) }

// may asks of a call what Session.permission asks of its reach.
func (g *grants) may(tool string, input json.RawMessage) bool { return g.allows(g.reach(tool, input)) }

func TestGrants(t *testing.T) {
	type call struct{ tool, input string }
	edit := call{"edit", `{"path":"a.go","oldText":"a","newText":"b"}`}
	write := call{"write", `{"path":"b.go","content":"x"}`}
	command := call{"bash", `{"command":"go test ./..."}`}
	other := call{"web", `{"url":"a","depth":1}`}

	tests := []struct {
		name    string
		granted call
		asked   call
		want    bool
	}{
		{"an edit allows another one, of another file", edit, write, true},
		{"a write allows edits", write, edit, true},
		{"the same command", command, command, true},
		{"the same command with another timeout", command, call{"bash", `{"command":"go test ./...","timeout":5}`}, true},
		{"a command with one more space", command, call{"bash", `{"command":"go test ./... "}`}, false},
		{"a command with something added", command, call{"bash", `{"command":"go test ./... && rm -rf ."}`}, false},
		{"another command behind a key that only looks like it", call{"bash", `{"command":"ls"}`}, call{"bash", `{"command":"rm -rf x","Command":"ls"}`}, false},
		{"an edit does not allow commands", edit, command, false},
		{"a command does not allow edits", command, edit, false},
		{"another tool with the same input, in any order", other, call{"web", `{"depth":1,"url":"a"}`}, true},
		{"another tool with another input", other, call{"web", `{"url":"a","depth":2}`}, false},
		{"the same input of another tool", other, call{"mail", other.input}, false},
		{"numbers that a float would join", call{"web", `{"n":9007199254740992}`}, call{"web", `{"n":9007199254740993}`}, false},
		{"a command that is not a text", call{"bash", `{}`}, call{"bash", `{"command":1}`}, false},
		{"an edit without a path", edit, call{"edit", `{"Path":"a.go"}`}, false},
		{"a yes to an edit without a path", call{"edit", `{}`}, call{"edit", `{}`}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := grants{dir: t.TempDir()}
			if g.may(tt.granted.tool, json.RawMessage(tt.granted.input)) {
				t.Fatal("allowed before any grant")
			}
			grant(&g, tt.granted.tool, json.RawMessage(tt.granted.input))
			if got := g.may(tt.asked.tool, json.RawMessage(tt.asked.input)); got != tt.want {
				t.Errorf("allows(%s %s) = %v, want %v", tt.asked.tool, tt.asked.input, got, tt.want)
			}
		})
	}

	// folders makes the one of the chat and another one out of it.
	folders := func(t *testing.T) (dir, out string) {
		t.Helper()
		root := t.TempDir()
		dir, out = filepath.Join(root, "proyecto"), filepath.Join(root, "proyecto-otro")
		for _, d := range []string{filepath.Join(dir, "sub"), out} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return dir, out
	}
	inside := func(t *testing.T, g *grants) {
		t.Helper()
		grant(g, "edit", pathInput("a.go"))
		if !g.may("write", pathInput(filepath.Join("sub", "nuevo", "b.go"))) {
			t.Fatal("a new file inside is asked about")
		}
	}
	asks := func(t *testing.T, g *grants, path string) {
		t.Helper()
		if g.may("edit", pathInput(path)) {
			t.Errorf("edit of %s is not asked about", path)
		}
		if got := g.reach("edit", pathInput(path)); got.covers != chat.CoversFile {
			t.Errorf("reach of %s = %+v", path, got)
		}
	}

	t.Run("a yes inside does not allow what is outside", func(t *testing.T) {
		dir, out := folders(t)
		g := grants{dir: dir}
		inside(t, &g)
		asks(t, &g, filepath.Join(out, "a.go"))
		asks(t, &g, "../proyecto-otro/a.go")
		asks(t, &g, "sub/../../proyecto-otro/a.go")
		asks(t, &g, "@../a.go")
		asks(t, &g, "~/a.go")
	})

	t.Run("a yes outside allows only that file", func(t *testing.T) {
		dir, out := folders(t)
		g := grants{dir: dir}
		file := filepath.Join(out, "a.go")
		grant(&g, "write", pathInput(file))
		if !g.may("edit", pathInput(file)) || !g.may("edit", pathInput("../proyecto-otro/a.go")) {
			t.Error("the same file is asked about again")
		}
		asks(t, &g, filepath.Join(out, "b.go"))
		if g.may("edit", pathInput("a.go")) {
			t.Error("a yes outside allows edits inside")
		}
	})

	t.Run("a link to a file outside", func(t *testing.T) {
		dir, out := folders(t)
		file := filepath.Join(out, "a.go")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		linkFile(t, file, filepath.Join(dir, "enlace.go"))
		g := grants{dir: dir}
		inside(t, &g)
		asks(t, &g, "enlace.go")
	})

	t.Run("a link to a folder outside", func(t *testing.T) {
		dir, out := folders(t)
		linkDir(t, out, filepath.Join(dir, "atajo"))
		g := grants{dir: dir}
		inside(t, &g)
		asks(t, &g, "atajo/a.go")
		asks(t, &g, "atajo/nueva/a.go")
	})

	t.Run("a broken link to outside", func(t *testing.T) {
		dir, out := folders(t)
		linkDir(t, filepath.Join(out, "no-existe"), filepath.Join(dir, "roto"))
		g := grants{dir: dir}
		inside(t, &g)
		asks(t, &g, "roto")
		asks(t, &g, "roto/a.go")
	})

	t.Run("a cycle is always asked about", func(t *testing.T) {
		dir, _ := folders(t)
		linkDir(t, filepath.Join(dir, "b"), filepath.Join(dir, "a"))
		linkDir(t, filepath.Join(dir, "a"), filepath.Join(dir, "b"))
		g := grants{dir: dir}
		inside(t, &g)
		grant(&g, "edit", pathInput("a/x"))
		if g.may("edit", pathInput("a/x")) {
			t.Error("a path that cannot be resolved is allowed")
		}
		if got := g.reach("edit", pathInput("a/x")); got.covers != chat.CoversOnce || got.file != "" {
			t.Errorf("reach = %+v", got)
		}
	})

	t.Run("the folder of the chat is a link", func(t *testing.T) {
		dir, out := folders(t)
		link := filepath.Join(filepath.Dir(dir), "enlace")
		linkDir(t, dir, link)
		g := grants{dir: link}
		inside(t, &g)
		if !g.may("edit", pathInput(filepath.Join(dir, "a.go"))) {
			t.Error("the real path of a file inside is asked about")
		}
		asks(t, &g, filepath.Join(out, "a.go"))
	})

	t.Run("capitals", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("only Windows ignores them")
		}
		dir, out := folders(t)
		g := grants{dir: dir}
		inside(t, &g)
		if !g.may("edit", pathInput(filepath.Join(strings.ToUpper(dir), "A.GO"))) {
			t.Error("the folder with other capitals is taken as outside")
		}
		grant(&g, "edit", pathInput(filepath.Join(out, "a.go")))
		if !g.may("edit", pathInput(filepath.Join(strings.ToUpper(out), "A.go"))) {
			t.Error("the same file with other capitals is asked about")
		}
	})

	t.Run("in Dynamic an edit of the folder runs, and one outside asks", func(t *testing.T) {
		dir, out := folders(t)
		g := grants{dir: dir, mode: chat.ModeDynamic}
		if !g.may("edit", pathInput("a.go")) {
			t.Error("the edit inside is asked about")
		}
		asks(t, &g, filepath.Join(out, "a.go"))
	})
}
