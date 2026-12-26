package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledPlugin(t *testing.T) {
	home, project, other := t.TempDir(), t.TempDir(), t.TempDir()
	config := filepath.Join(home, ".claude")
	put := func(dir, name, body string) {
		t.Helper()
		path := filepath.Join(dir, "plugins", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(scope, projectPath, v string) map[string]string {
		m := map[string]string{"scope": scope, "version": v}
		if projectPath != "" {
			m["projectPath"] = projectPath
		}
		return m
	}
	installed := func(key string, entries ...map[string]string) string {
		b, err := json.Marshal(map[string]any{"version": 2, "plugins": map[string]any{key: entries}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	market := func(name string, source map[string]string) string {
		b, err := json.Marshal(map[string]any{name: map[string]any{"source": source}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ours := map[string]string{"source": "github", "repo": "mananos/nxy.dev"}
	user := installed("nxy@nxy-dev", entry("user", "", "2.9.0"))

	cases := []struct {
		name, installed, markets string
		want                     Plugin
	}{
		{name: "nothing"},
		{name: "of the user", installed: user, markets: market("nxy-dev", ours), want: Plugin{"nxy@nxy-dev", "2.9.0"}},
		{name: "its main branch", installed: user, markets: market("nxy-dev", map[string]string{"source": "github", "repo": "Mananos/nxy.dev", "ref": "main"}), want: Plugin{"nxy@nxy-dev", "2.9.0"}},
		{name: "another name of the marketplace", installed: installed("nxy@mine_1.0", entry("user", "", "2.9.0")), markets: market("mine_1.0", ours), want: Plugin{"nxy@mine_1.0", "2.9.0"}},
		{name: "of this project", installed: installed("nxy@nxy-dev", entry("user", "", "2.8.0"), entry("project", project, "2.9.0")), markets: market("nxy-dev", ours), want: Plugin{"nxy@nxy-dev", "2.9.0"}},
		{name: "local of this project", installed: installed("nxy@nxy-dev", entry("local", project, "2.9.0")), markets: market("nxy-dev", ours), want: Plugin{"nxy@nxy-dev", "2.9.0"}},
		{name: "another folder", installed: installed("nxy@nxy-dev", entry("project", other, "2.9.0")), markets: market("nxy-dev", ours)},
		{name: "another plugin", installed: installed("foo@nxy-dev", entry("user", "", "2.9.0")), markets: market("nxy-dev", ours)},
		{name: "broken installed", installed: `{"plugins":`, markets: market("nxy-dev", ours)},
		{name: "not a version", installed: installed("nxy@nxy-dev", entry("user", "", "unknown")), markets: market("nxy-dev", ours)},
		{name: "no marketplaces", installed: user},
		{name: "broken marketplaces", installed: user, markets: `{"nxy-dev":`},
		{name: "unknown marketplace", installed: user, markets: market("other", ours)},
		{name: "local marketplace", installed: user, markets: market("nxy-dev", map[string]string{"source": "directory", "path": "/x/nxy.dev"})},
		{name: "another repo", installed: user, markets: market("nxy-dev", map[string]string{"source": "github", "repo": "someone/nxy.dev"})},
		{name: "another branch", installed: user, markets: market("nxy-dev", map[string]string{"source": "github", "repo": "mananos/nxy.dev", "ref": "next"})},
		{name: "a name with spaces", installed: installed("nxy@a b", entry("user", "", "2.9.0")), markets: market("a b", ours)},
		{name: "a name with a command", installed: installed("nxy@a&calc", entry("user", "", "2.9.0")), markets: market("a&calc", ours)},
		{name: "a name like a flag", installed: installed("nxy@-x", entry("user", "", "2.9.0")), markets: market("-x", ours)},
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := os.RemoveAll(config); err != nil {
				t.Fatal(err)
			}
			if c.installed != "" {
				put(config, "installed_plugins.json", c.installed)
			}
			if c.markets != "" {
				put(config, "known_marketplaces.json", c.markets)
			}
			got, ok := InstalledPlugin(home, project)
			if got != c.want || ok != (c.want != Plugin{}) {
				t.Errorf("got %+v %v, want %+v", got, ok, c.want)
			}
		})
	}

	t.Run("CLAUDE_CONFIG_DIR", func(t *testing.T) {
		if err := os.RemoveAll(config); err != nil {
			t.Fatal(err)
		}
		put(config, "installed_plugins.json", user)
		put(config, "known_marketplaces.json", market("nxy-dev", ours))
		own := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", own)
		if got, ok := InstalledPlugin(home, project); ok {
			t.Errorf("the one of home was read: %+v", got)
		}
		put(own, "installed_plugins.json", installed("nxy@nxy-dev", entry("user", "", "2.7.0")))
		put(own, "known_marketplaces.json", market("nxy-dev", ours))
		if got, _ := InstalledPlugin(home, project); got != (Plugin{"nxy@nxy-dev", "2.7.0"}) {
			t.Errorf("got %+v", got)
		}
	})
}
