package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/configedit"
)

func TestConfigShowAndSet(t *testing.T) {
	isolate(t)
	t.Setenv("NXY_FILTER", "")
	t.Setenv("NXY_ENGINE", "")
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	userCfg := filepath.Join(os.Getenv("NXY_HOME"), "config.json")
	repoCfg := filepath.Join(repo, ".nxy", "config.json")

	code, out, _ := runCmd(t, "", "config", "--cwd", repo)
	if code != 0 || !strings.Contains(out, "modules.filter") || !strings.Contains(out, "(predeterminado)") ||
		!strings.Contains(out, "roles.reviewer-quick.model") || !strings.Contains(out, "no existe") ||
		!strings.Contains(out, "nxy config set <clave>") {
		t.Fatalf("show (%d):\n%s", code, out)
	}

	// default scope is the user's file
	code, out, _ = runCmd(t, "", "config", "set", "roles.planner.model", "opus", "--cwd", repo)
	if code != 0 || !strings.Contains(out, "roles.planner.model = opus en ") || !strings.Contains(out, " bytes)") {
		t.Fatalf("set (%d):\n%s", code, out)
	}
	if _, err := os.Stat(repoCfg); err == nil {
		t.Error("the repo file was written without --repo")
	}
	_, out, _ = runCmd(t, "", "config", "show", "--cwd", repo)
	if !strings.Contains(out, "opus") || !strings.Contains(out, "(usuario)") {
		t.Errorf("show after set:\n%s", out)
	}

	// --repo wins and keeps the other keys of the file
	if err := os.MkdirAll(filepath.Dir(repoCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(repoCfg, []byte("{\n  \"zeta\": 1,\n  \"modules\": {\n    \"metrics\": false\n  }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "", "config", "set", "modules.filter", "false", "--repo", "--cwd", repo)
	if code != 0 || !strings.Contains(out, "modules.filter = false en ") {
		t.Fatalf("set --repo (%d):\n%s", code, out)
	}
	got, _ := os.ReadFile(repoCfg)
	if s := string(got); !strings.Contains(s, `"zeta": 1`) || !strings.Contains(s, `"metrics": false`) || !strings.Contains(s, `"filter": false`) {
		t.Errorf("repo config:\n%s", s)
	}
	_, out, _ = runCmd(t, "", "config", "--cwd", repo)
	if !strings.Contains(out, "(repo)") {
		t.Errorf("source repo missing:\n%s", out)
	}

	// default removes the key and prunes what is left empty
	code, out, _ = runCmd(t, "", "config", "set", "roles.planner.model", "default", "--cwd", repo)
	if code != 0 || !strings.Contains(out, "roles.planner.model vuelve al predeterminado en ") {
		t.Fatalf("default (%d):\n%s", code, out)
	}
	got, _ = os.ReadFile(userCfg)
	if strings.Contains(string(got), "roles") {
		t.Errorf("user config:\n%s", got)
	}

	// invalid keys and values write nothing
	for _, c := range [][]string{{"nope", "x"}, {"roles.planner.model", "gpt"}, {"modules.filter", "3"}} {
		before, _ := os.ReadFile(userCfg)
		code, out, _ = runCmd(t, "", append([]string{"config", "set"}, append(c, "--cwd", repo)...)...)
		after, _ := os.ReadFile(userCfg)
		if code != 1 || !strings.Contains(out, "campo desconocido") && !strings.Contains(out, "valor inválido") || string(before) != string(after) {
			t.Errorf("%v (%d): %s", c, code, out)
		}
	}
	if code, _, _ := runCmd(t, "", "config", "set", "modules.filter"); code != 1 {
		t.Errorf("set without value: %d", code)
	}
}

// `config set` writes through JSONDoc (to keep the key order) but must land where configedit.SetPath,
// the tested and golden logic, lands: set, overwrite and delete with prune.
func TestConfigSetMatchesConfigeditSetPath(t *testing.T) {
	isolate(t)
	userCfg := filepath.Join(os.Getenv("NXY_HOME"), "config.json")
	if err := os.WriteFile(userCfg, []byte("{\n  \"zeta\": 1,\n  \"roles\": {\n    \"planner\": {\n      \"model\": \"opus\"\n    }\n  }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	decode := func() map[string]any {
		b, err := os.ReadFile(userCfg)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	steps := []struct {
		key, raw string
		value    any
	}{
		{"roles.planner.effort", "high", "high"},
		{"roles.planner.model", "sonnet", "sonnet"},
		{"modules.filter", "false", false},
		{"roles.planner.model", "default", nil},
		{"roles.planner.effort", "default", nil},
		{"modules.filter", "default", nil},
		{"roles.scout.model", "default", nil},
	}
	for _, s := range steps {
		f, ok := configedit.Lookup(s.key)
		if !ok {
			t.Fatalf("%s is not a field", s.key)
		}
		want := configedit.SetPath(decode(), f.Path, s.value)
		if code, out, _ := runCmd(t, "", "config", "set", s.key, s.raw, "--cwd", t.TempDir()); code != 0 {
			t.Fatalf("%s %s (%d): %s", s.key, s.raw, code, out)
		}
		if got := decode(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s: wrote %v, SetPath gives %v", s.key, s.raw, got, want)
		}
	}
	if got := decode(); !reflect.DeepEqual(got, map[string]any{"zeta": float64(1)}) {
		t.Errorf("final = %v", got)
	}
}

func TestConfigSetBrokenFileUntouched(t *testing.T) {
	isolate(t)
	userCfg := filepath.Join(os.Getenv("NXY_HOME"), "config.json")
	if err := os.WriteFile(userCfg, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runCmd(t, "", "config", "set", "filter.engine", "rtk", "--cwd", t.TempDir())
	if code != 1 || !strings.Contains(out, "está roto; no se toca") {
		t.Fatalf("(%d): %s", code, out)
	}
	if b, _ := os.ReadFile(userCfg); string(b) != "{ not json" {
		t.Errorf("file changed: %s", b)
	}
	_, out, _ = runCmd(t, "", "config", "--cwd", t.TempDir())
	if !strings.Contains(out, "(roto)") {
		t.Errorf("show:\n%s", out)
	}
}

func TestInvalidRoleValueIsWarnedInShowAndView(t *testing.T) {
	isolate(t)
	userCfg := filepath.Join(os.Getenv("NXY_HOME"), "config.json")
	if err := os.WriteFile(userCfg, []byte(`{"roles":{"planner":{"effort":"ultra"},"scout":{"effort":"xhigh"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	code, out, _ := runCmd(t, "", "config", "--cwd", cwd)
	if code != 0 || !strings.Contains(out, "Avisos") || !strings.Contains(out, `roles.planner.effort: valor inválido "ultra"`) || strings.Contains(out, "roles.scout.effort: valor inválido") {
		t.Fatalf("show (%d):\n%s", code, out)
	}
	cfg, err := newViewSource(nil, os.Getenv, cwd, time.Now, time.UTC).Config(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Warnings) != 1 || !strings.Contains(cfg.Warnings[0], `roles.planner.effort: valor inválido "ultra"`) {
		t.Fatalf("view warnings = %v", cfg.Warnings)
	}
}

func TestConfigShellLang(t *testing.T) {
	isolate(t)
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	show := func() string {
		_, out, _ := runCmd(t, "", "config", "show", "--cwd", repo)
		return out
	}
	row := func(value, source string) string {
		return fmt.Sprintf("\nShell\n  %-32s %-8s (%s)\n", "shell.lang", value, source)
	}
	if out := show(); !strings.Contains(out, row("-", "predeterminado")) {
		t.Errorf("without the key:\n%s", out)
	}
	if code, out, _ := runCmd(t, "", "config", "set", "shell.lang", "en", "--cwd", repo); code != 0 {
		t.Fatalf("set (%d): %s", code, out)
	}
	if out := show(); !strings.Contains(out, row("en", "usuario")) {
		t.Errorf("user:\n%s", out)
	}
	if code, out, _ := runCmd(t, "", "config", "set", "shell.lang", "es", "--repo", "--cwd", repo); code != 0 {
		t.Fatalf("set --repo (%d): %s", code, out)
	}
	if out := show(); !strings.Contains(out, row("es", "repo")) {
		t.Errorf("repo:\n%s", out)
	}
	code, out, _ := runCmd(t, "", "config", "set", "shell.lang", "fr", "--cwd", repo)
	if code != 1 || !strings.Contains(out, "valor inválido para shell.lang: fr") {
		t.Errorf("fr (%d): %s", code, out)
	}
	if code, out, _ := runCmd(t, "", "config", "set", "shell.lang", "default", "--repo", "--cwd", repo); code != 0 {
		t.Fatalf("default (%d): %s", code, out)
	}
	if out := show(); !strings.Contains(out, row("en", "usuario")) {
		t.Errorf("after default:\n%s", out)
	}
}

func TestConfigShellKeys(t *testing.T) {
	isolate(t)
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	userCfg := filepath.Join(os.Getenv("NXY_HOME"), "config.json")
	repoCfg := filepath.Join(repo, ".nxy", "config.json")
	show := func() string {
		_, out, _ := runCmd(t, "", "config", "show", "--cwd", repo)
		return out
	}
	row := func(key, value, source string) string {
		return fmt.Sprintf("  %-32s %-8s (%s)\n", key, value, source)
	}

	out := show()
	for _, c := range [][2]string{
		{"shell.sound_done", "soft"}, {"shell.sound_failed", "low"}, {"shell.sound_waiting", "double"},
		{"shell.sound_after", "10"}, {"shell.context_notice", "80"}, {"shell.searcher", "auto"},
	} {
		if !strings.Contains(out, row(c[0], c[1], "predeterminado")) {
			t.Errorf("default of %s is not %s:\n%s", c[0], c[1], out)
		}
	}

	for _, c := range [][2]string{
		{"shell.sound_done", "double"}, {"shell.sound_failed", "soft"}, {"shell.sound_waiting", "low"},
		{"shell.sound_after", "30"}, {"shell.context_notice", "0"}, {"shell.searcher", "brave"},
	} {
		if code, out, _ := runCmd(t, "", "config", "set", c[0], c[1], "--cwd", repo); code != 0 {
			t.Fatalf("set %v (%d): %s", c, code, out)
		}
		if out := show(); !strings.Contains(out, row(c[0], c[1], "usuario")) {
			t.Errorf("show after set %v:\n%s", c, out)
		}
	}
	// the numbers are saved as numbers
	saved, _ := os.ReadFile(userCfg)
	for _, want := range []string{`"sound_after": 30`, `"context_notice": 0`} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("missing %s:\n%s", want, saved)
		}
	}

	for _, c := range [][2]string{
		{"shell.sound_done", "loud"}, {"shell.sound_after", "7"}, {"shell.sound_after", "soon"},
		{"shell.context_notice", "101"}, {"shell.context_notice", "true"}, {"shell.searcher", "nope"},
	} {
		code, out, _ := runCmd(t, "", "config", "set", c[0], c[1], "--cwd", repo)
		after, _ := os.ReadFile(userCfg)
		if code != 1 || !strings.Contains(out, "valor inválido para "+c[0]) || string(after) != string(saved) {
			t.Errorf("%v (%d): %s", c, code, out)
		}
	}

	// a repo does not choose the searcher
	code, out, _ := runCmd(t, "", "config", "set", "shell.searcher", "exa", "--repo", "--cwd", repo)
	if _, err := os.Stat(repoCfg); code != 1 || !strings.Contains(out, "shell.searcher") || err == nil {
		t.Errorf("set --repo (%d): %s", code, out)
	}
	if err := os.MkdirAll(filepath.Dir(repoCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(repoCfg, []byte(`{"shell":{"searcher":"exa"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := show(); !strings.Contains(out, row("shell.searcher", "brave", "usuario")) {
		t.Errorf("the repo chose the searcher:\n%s", out)
	}
	cfg, err := newViewSource(nil, os.Getenv, repo, time.Now, time.UTC).Config(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range cfg.Settings {
		if s.ID != "shell.searcher" {
			continue
		}
		found = true
		if s.Value != "brave" || s.Source != "user" || len(s.Actions) != 1 {
			t.Errorf("view of shell.searcher: %+v", s)
		}
	}
	if !found {
		t.Error("the view has no shell.searcher")
	}

	// every searcher the shell knows can be chosen
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "host", "pi", "searchers.json"))
	if err != nil {
		t.Fatal(err)
	}
	var known map[string]any
	if err := json.Unmarshal(raw, &known); err != nil {
		t.Fatal(err)
	}
	field, _ := configedit.Lookup("shell.searcher")
	if len(field.Options) != len(known)+1 {
		t.Errorf("searchers: %d options, %d known", len(field.Options), len(known))
	}
	for name := range known {
		if ok, why := configedit.Validate("shell.searcher", name); !ok {
			t.Error(why)
		}
	}
}

func TestConfigCacheTTL(t *testing.T) {
	isolate(t)
	settings := filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")

	code, out, _ := runCmd(t, "", "config", "cache-ttl", "1h")
	if code != 0 || !strings.Contains(out, "promptCacheTtl = 1h en ") || !strings.Contains(out, "backup: ninguno") ||
		!strings.Contains(out, "Claude Code lo toma en la próxima sesión.") {
		t.Fatalf("1h, no file (%d):\n%s", code, out)
	}

	if err := os.WriteFile(settings, []byte("{\n  \"zeta\": 1,\n  \"alpha\": {\"x\": true}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "", "config", "cache-ttl", "1h")
	got, _ := os.ReadFile(settings)
	s := string(got)
	if code != 0 || !strings.Contains(out, "backup: ") || !strings.Contains(out, ".bak-nxy-") || !strings.Contains(out, "(se conservan 1)") ||
		strings.Index(s, `"zeta"`) > strings.Index(s, `"alpha"`) || !strings.Contains(s, `"promptCacheTtl": "1h"`) {
		t.Fatalf("1h (%d):\n%s\n%s", code, out, s)
	}

	for i := 0; i < 5; i++ {
		if code, _, _ := runCmd(t, "", "config", "cache-ttl", "off"); code != 0 {
			t.Fatal("off failed")
		}
	}
	got, _ = os.ReadFile(settings)
	if strings.Contains(string(got), "promptCacheTtl") || !strings.Contains(string(got), `"zeta": 1`) {
		t.Errorf("after off:\n%s", got)
	}
	baks, _ := filepath.Glob(settings + ".bak-nxy-*")
	if len(baks) != 3 {
		t.Errorf("backups kept = %d, want 3", len(baks))
	}

	if code, out, _ := runCmd(t, "", "config", "cache-ttl", "2h"); code != 1 || !strings.Contains(out, "uso: cache-ttl 1h|off") {
		t.Errorf("bad arg (%d): %s", code, out)
	}
	if err := os.WriteFile(settings, []byte("[1]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runCmd(t, "", "config", "cache-ttl", "off"); code != 1 || !strings.Contains(out, "está roto; no se toca") {
		t.Errorf("broken (%d): %s", code, out)
	}
}
