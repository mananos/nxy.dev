package pi

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// noClaude leaves claude out of what is found in PATH.
func noClaude(t *testing.T) {
	t.Helper()
	lookPath = func(name string) (string, error) {
		if name == "claude" {
			return "", exec.ErrNotFound
		}
		return exec.LookPath(name)
	}
	t.Cleanup(func() { lookPath = exec.LookPath })
}

func TestLoginProgram(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	_, cli := npmDir(t, pkgJSON("1.10.0"))
	t.Setenv("NXY_PI", cli)
	cli, err := filepath.EvalSymlinks(cli)
	if err != nil {
		t.Fatal(err)
	}
	lookPath = func(name string) (string, error) { return filepath.Join("programas", name), nil }
	t.Cleanup(func() { lookPath = exec.LookPath })

	node, claude := filepath.Join("programas", "node"), filepath.Join("programas", "claude")
	own := "CLAUDE_CONFIG_DIR=" + filepath.Join(home, "pi", "claude")
	safe := "NoDefaultCurrentDirectoryInExePath=1"
	for _, c := range []struct {
		provider  string
		way       chat.LoginWay
		argv, env []string
	}{
		{"anthropic", chat.LoginBrowser, []string{node, cli, "auth", "login", "anthropic"}, []string{safe}},
		{"anthropic", chat.LoginNoBrowser, []string{node, cli, "auth", "login", "anthropic", "--no-browser"}, []string{safe}},
		{"anthropic", chat.LoginKey, []string{node, cli, "auth", "login", "anthropic", "--api-key"}, []string{safe}},
		{"claude-bridge", chat.LoginBrowser, []string{claude, "auth", "login"}, []string{own, safe}},
		{"claude-bridge", chat.LoginNoBrowser, []string{claude, "auth", "login"}, []string{"BROWSER=true", own, safe}},
	} {
		got, err := LoginProgram(c.provider, c.way)
		if err != nil {
			t.Errorf("%s %s: %v", c.provider, c.way, err)
			continue
		}
		slices.Sort(got.Env)
		if !reflect.DeepEqual(got.Argv, c.argv) || !reflect.DeepEqual(got.Env, c.env) || got.Dir != home {
			t.Errorf("%s %s: %+v", c.provider, c.way, got)
		}
	}

	t.Run("an id that would be an option, or a way it does not have", func(t *testing.T) {
		for provider, way := range map[string]chat.LoginWay{
			"-x":            chat.LoginBrowser,
			"--api-key":     chat.LoginKey,
			"":              chat.LoginBrowser,
			"claude-bridge": chat.LoginKey,
			"anthropic":     "otra",
		} {
			got, err := LoginProgram(provider, way)
			if err == nil || got.Argv != nil {
				t.Errorf("%q %q: %+v, %v", provider, way, got, err)
			}
		}
	})

	t.Run("a program that is not there", func(t *testing.T) {
		noClaude(t)
		_, err := LoginProgram("claude-bridge", chat.LoginBrowser)
		if !errors.Is(err, ErrNoProgram) {
			t.Fatalf("err = %v", err)
		}
		for _, w := range []*words.Words{es, words.New("en")} {
			if got := w.Error(err); !strings.Contains(got, "claude") || !strings.Contains(got, "npm i -g @anthropic-ai/claude-code") {
				t.Errorf("%s: %q", w.Lang(), got)
			}
		}
		t.Setenv("NXY_PI", "")
		t.Setenv("PATH", t.TempDir())
		if _, err := LoginProgram("anthropic", chat.LoginBrowser); !errors.Is(err, ErrNoPi) {
			t.Errorf("without Pi: %v", err)
		}
	})
}

func TestPreflightBridge(t *testing.T) {
	bridged := Options{Env: []string{fakeModeVar + "=solo puente"}}

	t.Run("signed in", func(t *testing.T) {
		log := filepath.Join(t.TempDir(), "claude.jsonl")
		t.Setenv(fakeClaudeLogVar, log)
		if err := open(t, bridged).s.Preflight(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var run claudeRun
		if err := json.Unmarshal(data, &run); err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		home := os.Getenv("NXY_HOME")
		if !reflect.DeepEqual(run.Args, []string{"auth", "status"}) || run.Config != filepath.Join(home, "pi", "claude") {
			t.Errorf("run = %+v", run)
		}
		sameFile(t, run.Dir, home)
	})

	t.Run("signed out: there is no provider", func(t *testing.T) {
		t.Setenv(fakeClaudeVar, "fuera")
		err := open(t, bridged).s.Preflight()
		if !errors.Is(err, ErrNoProvider) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("not knowing does not stop", func(t *testing.T) {
		t.Run("without claude", func(t *testing.T) {
			noClaude(t)
			if err := open(t, bridged).s.Preflight(); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("claude does not answer", func(t *testing.T) {
			t.Setenv(fakeClaudeVar, "cuelga")
			old := controlTimeout
			controlTimeout = 300 * time.Millisecond
			t.Cleanup(func() { controlTimeout = old })
			if err := open(t, bridged).s.Preflight(); err != nil {
				t.Fatal(err)
			}
		})
	})

	t.Run("with another provider it is not waited for, nor on closing", func(t *testing.T) {
		t.Setenv(fakeClaudeVar, "cuelga")
		old := controlTimeout
		controlTimeout = time.Minute
		t.Cleanup(func() { controlTimeout = old })
		for _, o := range []Options{{Env: []string{fakeModeVar + "=puente"}}, bridged} {
			o.CheckLogin = true
			c := open(t, o)
			if err := c.s.Ready(); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			if o.Env[0] != bridged.Env[0] {
				if err := c.s.Preflight(); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.s.Close(); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took > 20*time.Second {
				t.Errorf("%v: took %v", o.Env, took)
			}
		}
	})

	t.Run("the list says whether claude is signed in", func(t *testing.T) {
		ready := func(t *testing.T) bool {
			t.Helper()
			got, err := open(t, Options{}).s.Providers("")
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(got, func(p chat.Provider) bool { return p.ID == "claude-bridge" })
			if i < 0 {
				t.Fatalf("providers = %+v", got)
			}
			return got[i].Ready
		}
		if !ready(t) {
			t.Error("signed in: not ready")
		}
		t.Setenv(fakeClaudeVar, "fuera")
		if ready(t) {
			t.Error("signed out: ready")
		}
		noClaude(t)
		if !ready(t) { // what Pi says stays
			t.Error("unknown: not ready")
		}
	})
}

func TestLoginProviders(t *testing.T) {
	account := []chat.LoginWay{chat.LoginBrowser, chat.LoginNoBrowser}
	key := []chat.LoginWay{chat.LoginKey}

	t.Run("who is ready and how to sign in to each", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Providers("")
		if err != nil {
			t.Fatal(err)
		}
		// the bridge takes only an account, whatever Pi says; one with no way in
		// is left out
		want := []chat.Provider{
			{ID: "anthropic", Name: "Anthropic", Ready: true, Ways: append(slices.Clone(account), chat.LoginKey)},
			{ID: "nuevo", Name: "Nuevo", Ways: key},
			{ID: "claude-bridge", Name: "Claude", Ready: true, Ways: account},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("providers = %+v", got)
		}
		c.send("hola") // nothing of the list was shown before the turn
		c.until(ofType(chat.TurnEnded))
		for _, e := range c.events {
			if e.Type == chat.Notice || e.Type == chat.Question || strings.Contains(e.Text, "Anthropic") {
				t.Errorf("event = %+v", e)
			}
		}
	})

	t.Run("refreshing one brings its models without launching again", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Providers("nuevo")
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(got, func(p chat.Provider) bool { return p.ID == "nuevo" }); i < 0 || !got[i].Ready {
			t.Errorf("providers = %+v", got)
		}
		models, err := c.s.Models()
		if err != nil || !slices.ContainsFunc(models, func(m chat.ModelInfo) bool { return m.Provider == "nuevo" }) {
			t.Errorf("models = %+v, %v", models, err)
		}
		if n := len(c.launches()); n != 1 {
			t.Errorf("launches = %d", n)
		}
		var asked []string
		for _, e := range c.received() {
			if e.Type == "prompt" {
				asked = append(asked, e.Message)
			}
		}
		if !reflect.DeepEqual(asked, []string{"/nxy-proveedores nuevo"}) {
			t.Errorf("prompts = %q", asked)
		}
	})

	t.Run("an answer without the list is a clear error", func(t *testing.T) {
		c := open(t, Options{Env: []string{fakeModeVar + "=sin proveedores"}})
		got, err := c.s.Providers("")
		if err == nil || !strings.Contains(es.Error(err), "qué proveedores hay") {
			t.Errorf("providers = %+v, %v", got, err)
		}
	})

	t.Run("the command of nxy is not offered", func(t *testing.T) {
		c := open(t, Options{})
		got, err := c.s.Commands()
		if err != nil || len(got) != 0 {
			t.Errorf("commands = %q, %v", got, err)
		}
	})
}
