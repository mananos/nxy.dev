package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/goldentest"
	"github.com/mananos/nxy.dev/v2/internal/scout"
)

func shellPlaces(f scout.Found) []string {
	var out []string
	for _, p := range f.Places {
		out = append(out, p.Source+" "+p.Path)
	}
	return out
}

// noTools leaves rg and codegraph out, whatever this machine has.
func noTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("CODEGRAPH_DIR", "")
	t.Setenv("NXY_CODEGRAPH_PATH", filepath.Join(t.TempDir(), "no-codegraph"))
}

func TestShellLocate(t *testing.T) {
	isolate(t)
	noTools(t)
	user, repo := t.TempDir(), t.TempDir()
	writeTree(t, repo, map[string]string{
		"src/a.js": "export function cancelBooking(id) {\n  return id;\n}\n",
		"src/b.js": "cancelBooking(1);\n",
		"web.key":  "cancelBooking\n",
	})
	l := newShellLocator(user)
	// rg is looked for in places of the system that a test cannot empty
	text := &shellText{}
	text.rg.once.Do(func() {})
	l.Text = text

	ask := func() scout.Found {
		return l.Places(context.Background(), repo, "cancelBooking", scout.SearchOpts{Codegraph: true})
	}
	if got, want := shellPlaces(ask()), []string{"index src/a.js", "text src/b.js"}; !slices.Equal(got, want) {
		t.Fatalf("places = %v, want %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(repo, ".nxy")); err == nil {
		t.Fatal("the shell writes in the project")
	}
	found, _ := filepath.Glob(filepath.Join(user, "shell", "index", "*", "repomap.tsv"))
	if len(found) != 1 {
		t.Fatalf("index files = %v", found)
	}
	writeTree(t, repo, map[string]string{"src/c.js": "export function cancelBooking() {}\n"})
	if got := shellPlaces(ask()); !slices.Contains(got, "index src/c.js") {
		t.Errorf("the index is not brought up to date: %v", got)
	}
}

func TestShellLocateUsesWhatIsInstalled(t *testing.T) {
	isolate(t)
	stubs := goldentest.LocateStubs(t) // needs go in the PATH
	noTools(t)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	t.Setenv("PATH", stubs)
	t.Setenv("NXY_CODEGRAPH_PATH", filepath.Join(stubs, "codegraph"+ext))
	table, _ := json.Marshal(map[string]any{
		"rg":        map[string]any{"booking": map[string]any{"stdout": "./from/rg.js:2:a booking\n"}, "-w:booking": map[string]any{"stdout": "./from/rg.js:2:a booking\n"}},
		"codegraph": map[string]any{"callers cancelBooking": map[string]any{"stdout": "function    handler\n  from/graph.js:10\n"}},
	})
	path := filepath.Join(t.TempDir(), "table.json")
	mustWrite(t, path, string(table))
	t.Setenv("NXY_GOLDEN_LOCATE_TABLE", path)
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"src/a.js": "export function cancelBooking() {}\n"})
	l := newShellLocator(t.TempDir())
	ask := func(q string) []string {
		return shellPlaces(l.Places(context.Background(), repo, q, scout.SearchOpts{Codegraph: true}))
	}

	if got := ask("the booking"); !slices.Contains(got, "text from/rg.js") {
		t.Errorf("rg is not used: %v", got)
	}
	// without the index of codegraph in the repo it is not asked
	if got := ask("cancelBooking"); slices.Contains(got, "codegraph from/graph.js") {
		t.Errorf("codegraph without its index: %v", got)
	}
	writeTree(t, repo, map[string]string{".codegraph/db": ""})
	if got := ask("cancelBooking"); !slices.Contains(got, "codegraph from/graph.js") {
		t.Errorf("codegraph is not used: %v", got)
	}
}

// TestShellLocateHidesSecrets: nothing of a file with keys is found, by its name,
// by what it says, or because rg or codegraph give it, and nothing out of the
// folder.
func TestShellLocateHidesSecrets(t *testing.T) {
	isolate(t)
	stubs := goldentest.LocateStubs(t) // needs go in the PATH
	noTools(t)
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	t.Setenv("PATH", stubs)
	t.Setenv("NXY_CODEGRAPH_PATH", filepath.Join(stubs, "codegraph"+ext))
	secrets := []string{".env", ".env.local", "id.pem", "server.key", "auth.json", ".credentials.json", ".aws/credentials", ".ssh/id_rsa", "src/../.env", "../fuera.js", "src/../../fuera.js"}
	rows := ""
	for _, name := range secrets {
		rows += "./" + name + ":1:cancelBooking ZAFIRO\n"
	}
	graph := "function    handler\n  src/c.js:1\n"
	for _, name := range secrets {
		graph += "function    ZAFIRO\n  " + name + ":1\n"
	}
	answer := map[string]any{"stdout": rows + "./src/b.js:1:cancelBooking(1)\n"}
	table, _ := json.Marshal(map[string]any{
		"rg":        map[string]any{"cancelBooking": answer, "-w:cancelBooking": answer},
		"codegraph": map[string]any{"callers cancelBooking": map[string]any{"stdout": graph}},
	})
	path := filepath.Join(t.TempDir(), "table.json")
	mustWrite(t, path, string(table))
	t.Setenv("NXY_GOLDEN_LOCATE_TABLE", path)
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	mustWrite(t, filepath.Join(root, "fuera.js"), "export function cancelBooking() {} // ZAFIRO\n")
	writeTree(t, repo, map[string]string{
		".codegraph/db":  "",
		".env":           "cancelBooking=ZAFIRO\n",
		"server.key":     "cancelBooking ZAFIRO\n",
		".aws/conf.js":   "export function cancelBooking() {} // ZAFIRO\n",
		"src/a.js":       "export function cancelBooking() {}\n",
		"src/b.js":       "cancelBooking(1)\n",
		"src/c.js":       "handler()\n",
		"src/auth.json":  "cancelBooking ZAFIRO\n",
		"src/x.pem":      "cancelBooking ZAFIRO\n",
		"src/.env.local": "cancelBooking ZAFIRO\n",
	})
	l := newShellLocator(t.TempDir())
	// without codegraph the users come from rg, and with it from codegraph
	for _, c := range []struct {
		codegraph bool
		want      []string
	}{
		{false, []string{"index src/a.js", "text src/b.js"}},
		{true, []string{"index src/a.js", "codegraph src/c.js"}},
	} {
		f := l.Places(context.Background(), repo, "cancelBooking", scout.SearchOpts{Codegraph: c.codegraph})
		if got := shellPlaces(f); !slices.Equal(got, c.want) {
			t.Errorf("codegraph %v: places = %v, want %v", c.codegraph, got, c.want)
		}
		for _, p := range f.Places {
			if strings.Contains(p.Text+p.Name, "ZAFIRO") {
				t.Errorf("it shows what a file with keys says: %+v", p)
			}
		}
	}
}
