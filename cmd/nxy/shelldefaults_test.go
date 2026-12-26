package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// lastSaid is the last value of field in the only session saved.
func (w *shellWorld) lastSaid(field string) string {
	w.t.Helper()
	files, err := filepath.Glob(filepath.Join(w.home, "sessions", "*", "*.jsonl"))
	if err != nil || len(files) != 1 {
		w.t.Fatalf("%q, %v", files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		w.t.Fatal(err)
	}
	all := regexp.MustCompile(`"`+field+`":"([^"]*)"`).FindAllStringSubmatch(string(b), -1)
	if all == nil {
		return ""
	}
	return all[len(all)-1][1]
}

func TestShellDefaults(t *testing.T) {
	const saved = `{"shell":{"model":"otro/dos","effort":"low"}}`

	t.Run("both are written with the rest as it was", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		mustWrite(t, path, `{"roles":{"scout":{"model":"haiku"}},"shell":{"lang":"en"},"de otro":[1,2]}`)
		if err := keepShellDefaults(path, "otro/dos", "low"); err != nil {
			t.Fatal(err)
		}
		if model, effort := shellDefaults(path); model != "otro/dos" || effort != "low" {
			t.Fatalf("saved %q %q", model, effort)
		}
		doc, _, err := platform.ReadJSONDoc(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct{ a, b, want string }{{"roles", "scout", "haiku"}, {"shell", "lang", "en"}} {
			got, _ := doc.Get(c.a, c.b)
			if m, ok := got.(map[string]any); ok {
				got = m["model"]
			}
			if got != c.want {
				t.Errorf("%s.%s = %v", c.a, c.b, got)
			}
		}
		if !doc.Has("de otro") {
			t.Error("a key of another was lost")
		}
		// a level that is not known does not stay from another model
		if err := keepShellDefaults(path, "falso/uno", ""); err != nil {
			t.Fatal(err)
		}
		if model, effort := shellDefaults(path); model != "falso/uno" || effort != "" {
			t.Fatalf("saved %q %q", model, effort)
		}
	})

	t.Run("a broken config is not touched", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		mustWrite(t, path, `{"shell":`)
		if err := keepShellDefaults(path, "otro/dos", "low"); err == nil {
			t.Fatal("it was written")
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != `{"shell":` {
			t.Fatalf("%q, %v", b, err)
		}
		if model, effort := shellDefaults(path); model != "" || effort != "" {
			t.Fatalf("saved %q %q", model, effort)
		}
	})

	for name, c := range map[string]struct {
		config, repo  string
		args          []string
		model, effort string
	}{
		"nothing saved leaves Pi's":         {model: "falso/uno", effort: "off"},
		"what was saved":                    {config: saved, model: "otro/dos", effort: "low"},
		"the options over what was saved":   {config: saved, args: []string{"--model", "falso/uno", "--effort", "off"}, model: "falso/uno", effort: "off"},
		"one option and the other saved":    {config: saved, args: []string{"--effort", "off"}, model: "otro/dos", effort: "off"},
		"the config of the folder says not": {repo: saved, model: "falso/uno", effort: "off"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newShellWorld(t)
			if c.config != "" {
				mustWrite(t, filepath.Join(w.home, "config.json"), c.config)
			}
			if c.repo != "" {
				mustWrite(t, filepath.Join(".nxy", "config.json"), c.repo)
			}
			w.start(c.args...)
			// the model is named; the id is not waited for, because the name may
			// take its place before it is ever drawn
			w.expect(map[string]string{"falso/uno": "Uno", "otro/dos": "Dos"}[c.model])
			w.send("hola\r")
			w.expect("eco:hola")
			w.quit()
			if model, effort := w.lastSaid("model"), w.lastSaid("effort"); model != c.model || effort != c.effort {
				t.Errorf("it began with %q %q", model, effort)
			}
		})
	}

	for name, args := range map[string][]string{"continued": {"--continue"}, "resumed by its id": {"--resume"}} {
		t.Run("a chat "+name+" keeps its own", func(t *testing.T) {
			w := newShellWorld(t)
			mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
			w.open()
			w.send("hola\r")
			w.expect("eco:hola")
			w.quit()
			id := w.howToResume()
			mustWrite(t, filepath.Join(w.home, "config.json"), saved)
			if name != "continued" {
				args = []string{"--resume", id}
			}
			w.open(args...)
			w.send("sigue\r")
			w.expect("eco:sigue")
			w.quit()
			if model := w.lastSaid("model"); model != "falso/uno" {
				t.Errorf("it goes on with %q", model)
			}
		})
	}

	t.Run("the first Enter in /model saves for the next one, the second does not", func(t *testing.T) {
		w := newShellWorld(t)
		path := filepath.Join(w.home, "config.json")
		mustWrite(t, path, `{"shell":{"lang":"es"}}`)
		w.open()
		w.send("/model\r")
		w.showing("› Uno")
		w.send("dos")
		w.showing("› Dos")
		w.send("\r")
		w.expect("y en las nuevas")
		w.send("/model\r")
		w.showing("› Dos")
		w.send("uno")
		w.showing("› Uno")
		w.send("\r")
		w.expect("sólo en esta charla")
		w.quit()
		if model, _ := shellDefaults(path); model != "otro/dos" {
			t.Errorf("saved %q", model)
		}
	})

	t.Run("Ctrl+S in /model saves for the next one", func(t *testing.T) {
		w := newShellWorld(t)
		path := filepath.Join(w.home, "config.json")
		mustWrite(t, path, `{"shell":{"lang":"es"}}`)
		w.open()
		w.send("/model\r")
		w.showing("› Uno")
		w.send("dos")
		w.showing("› Dos")
		w.send("\x13")
		w.expect("y en las nuevas")
		w.quit()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if model, _ := shellDefaults(path); model != "otro/dos" || !strings.Contains(string(b), `"lang": "es"`) {
			t.Errorf("config = %s", b)
		}
	})
}
