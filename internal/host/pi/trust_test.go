package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// TestTrustProtected: what a folder brings that Pi only loads with trust.
func TestTrustProtected(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(root, "arriba", "abajo")
	for _, file := range []string{".pi/settings.json", ".pi/extensions/a.ts", ".pi/SYSTEM.md", ".pi/otro.txt", "AGENTS.md", "CLAUDE.md", ".agents/skills/s/SKILL.md", "../.agents/skills/s/SKILL.md"} {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(file)), "x")
	}
	// the ones of the person are theirs, not of the folder
	writeFile(t, filepath.Join(home, ".agents", "skills", "s", "SKILL.md"), "x")

	// those of the folders above the temporary one are of the machine
	inside := func(found []string) []string {
		var out []string
		for _, name := range found {
			if !filepath.IsAbs(name) {
				out = append(out, name)
			} else if strings.HasPrefix(platform.FolderKey(name), platform.FolderKey(root)+"/") {
				out = append(out, "arriba:"+filepath.Base(filepath.Dir(filepath.Dir(name))))
			}
		}
		return out
	}
	want := []string{".pi/settings.json", ".pi/extensions", ".pi/SYSTEM.md", ".agents/skills", "arriba:arriba"}
	if got := inside(Protected(dir)); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	empty := filepath.Join(root, "vacia")
	writeFile(t, filepath.Join(empty, "AGENTS.md"), "x")
	if got := inside(Protected(empty)); len(got) != 0 {
		t.Errorf("an empty one brings %q", got)
	}
	if got := inside(Protected(home)); len(got) != 0 {
		t.Errorf("the home brings %q", got)
	}
}

// TestTrustRunsCode: which of what a folder brings can run code.
func TestTrustRunsCode(t *testing.T) {
	above := filepath.Join(t.TempDir(), ".agents", "skills")
	for name, want := range map[string]bool{
		".pi/settings.json": true, ".pi/mcp.json": true, ".pi/extensions": true, ".pi/skills": true,
		".agents/skills": true, above: true,
		".pi/prompts": false, ".pi/themes": false, ".pi/SYSTEM.md": false, ".pi/APPEND_SYSTEM.md": false,
	} {
		if got := RunsCode(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// TestTrustDecided: what the Pi of the person already decided about a folder.
func TestTrustDecided(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "Proyecto", "hija")
	writeFile(t, filepath.Join(child, "x"), "")
	parent := filepath.Dir(child)
	real := func(dir string) string {
		t.Helper()
		out, err := filepath.EvalSymlinks(dir)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	trust := func(entries map[string]any) string {
		t.Helper()
		b, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	other := real(parent)
	if runtime.GOOS == "windows" {
		other = strings.ToUpper(other)
	}
	for _, c := range []struct {
		name, trust, settings string
		trusted, ok           bool
	}{
		{name: "nothing"},
		{name: "another folder", trust: trust(map[string]any{real(root) + "-otra": true})},
		{name: "a folder above", trust: trust(map[string]any{real(parent): true}), trusted: true, ok: true},
		{name: "the nearest one", trust: trust(map[string]any{real(parent): true, real(child): false}), ok: true},
		{name: "a null is not a decision", trust: trust(map[string]any{real(parent): true, real(child): nil}), trusted: true, ok: true},
		{name: "written another way", trust: trust(map[string]any{other: true}), trusted: true, ok: true},
		{name: "with a BOM", trust: "\ufeff" + trust(map[string]any{real(child): true}), trusted: true, ok: true},
		{name: "a broken file", trust: "{no"},
		{name: "a value of another kind", trust: trust(map[string]any{real(child): "si"})},
		{name: "always", settings: `{"defaultProjectTrust":"always"}`, trusted: true, ok: true},
		{name: "never", settings: `{"defaultProjectTrust":"never"}`, ok: true},
		{name: "ask", settings: `{"defaultProjectTrust":"ask"}`},
		{name: "broken settings", settings: "{no"},
		{name: "a broken file and always", trust: "{no", settings: `{"defaultProjectTrust":"always"}`, trusted: true, ok: true},
		{name: "saved before the default", trust: trust(map[string]any{real(child): false}), settings: `{"defaultProjectTrust":"always"}`, ok: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			agent := t.TempDir()
			t.Setenv("PI_CODING_AGENT_DIR", agent)
			for file, content := range map[string]string{"trust.json": c.trust, "settings.json": c.settings} {
				if content != "" {
					writeFile(t, filepath.Join(agent, file), content)
				}
			}
			if trusted, ok := Decided(child); trusted != c.trusted || ok != c.ok {
				t.Errorf("got %v, %v; want %v, %v", trusted, ok, c.trusted, c.ok)
			}
			// nothing of Pi is written
			if entries, _ := os.ReadDir(agent); len(entries) > 2 {
				t.Errorf("in the folder of Pi: %v", entries)
			}
		})
	}
}

// TestTrustArgs: every Pi of a conversation is told the same about the trust.
func TestTrustArgs(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		trust *bool
		want  []string
	}{{&yes, []string{"--approve"}}, {&no, []string{"--no-approve"}}, {nil, nil}} {
		s := open(t, Options{Trust: c.trust})
		s.send("hola")
		s.until(ofType(chat.TurnEnded))
		if err := s.s.Restart(); err != nil {
			t.Fatal(err)
		}
		if err := s.s.Ready(); err != nil {
			t.Fatal(err)
		}
		s.send("caete")
		s.until(ofType(chat.TurnEnded))
		s.send("hola")
		launches := 0
		for _, e := range s.received() {
			if e.Argv == nil {
				continue
			}
			launches++
			got := slices.DeleteFunc(slices.Clone(e.Argv), func(a string) bool { return a != "--approve" && a != "--no-approve" })
			if !slices.Equal(got, c.want) {
				t.Errorf("launch %d was given %q, want %q", launches, got, c.want)
			}
		}
		if launches != 3 {
			t.Errorf("%d launches", launches)
		}
	}
}
