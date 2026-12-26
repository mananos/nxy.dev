package pi

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// notices is the text of every notice seen.
func (c *client) notices() []string {
	var out []string
	for _, e := range c.events {
		if e.Type == chat.Notice {
			out = append(out, e.Text)
		}
	}
	return out
}

// TestBridgeNoticeOnlyOnInstall: the notice of personal use is told where the
// bridge is installed, and in no chat.
func TestBridgeNoticeOnlyOnInstall(t *testing.T) {
	bridged := []string{fakeModeVar + "=puente"}
	saved := filepath.Join(t.TempDir(), "vieja.jsonl")
	writeFile(t, saved, "")
	addon, ok := AddonOf(Bridge)
	if !ok {
		t.Fatal("the bridge is not installed")
	}
	for lang, want := range map[string]string{"es": "sólo para uso propio", "en": "only for your own use"} {
		w := words.New(lang)
		if got := w.Say(addon.Notice); !strings.Contains(got, want) {
			t.Errorf("%s: on install it says %q", lang, got)
		}
		for name, o := range map[string]Options{
			"new":               {Words: w, Env: bridged},
			"new on the bridge": {Words: w, Env: bridged, Model: "claude-bridge/opus"},
			"resumed":           {Words: w, Env: bridged, Model: "claude-bridge/opus", Session: saved},
		} {
			t.Run(name+" in "+lang, func(t *testing.T) {
				c := open(t, o)
				for _, provider := range []string{"claude-bridge", "anthropic", "claude-bridge"} {
					if err := c.s.SetModel(provider, "opus"); err != nil {
						t.Fatal(err)
					}
				}
				c.send("hola")
				c.until(ofType(chat.TurnEnded))
				if got := c.notices(); len(got) != 0 {
					t.Errorf("notices = %q", got)
				}
			})
		}
	}
}

func TestProviders(t *testing.T) {
	bridged := []string{fakeModeVar + "=puente"}
	ownDir := filepath.Join(os.Getenv("NXY_HOME"), "pi", "claude")

	t.Run("the folder is only of the bridge", func(t *testing.T) {
		var got map[string]map[string]string
		c := open(t, Options{})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(c.received()[0].Providers), &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]map[string]string{"claude-bridge": {"CLAUDE_CONFIG_DIR": ownDir}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("providers = %v", got)
		}
	})

	t.Run("a login error sends to /login of the provider in use", func(t *testing.T) {
		for model, provider := range map[string]string{
			"anthropic/sonnet":   "anthropic",
			"claude-bridge/opus": "claude-bridge",
		} {
			want := "Para entrar, usá /login " + provider
			c := open(t, Options{Model: model, Env: bridged})
			err := c.s.Send("sin cuenta")
			if err == nil || !strings.Contains(es.Error(err), want) {
				t.Fatalf("%s: err = %v", model, err)
			}
			if got := es.Error(err); strings.Contains(got, ownDir) || strings.Contains(got, "auth login") {
				t.Errorf("%s: a command from outside: %q", model, got)
			}
			c.until(func(e chat.Event) bool { return e.Type == chat.Notice && e.Trouble == chat.TroubleLogin })
			if got := c.events[len(c.events)-1].Text; strings.Count(got, want) != 1 {
				t.Errorf("%s: notice = %q", model, got)
			}
		}
	})

	t.Run("how to sign in is said once, in both languages", func(t *testing.T) {
		for lang, head := range map[string]string{"es": "Para entrar, usá /login", "en": "To sign in, use /login"} {
			w := words.New(lang)
			for model, want := range map[string]string{
				"casa/chico":         "no\n" + head + " casa",
				"claude-bridge/opus": "no\n" + head + " claude-bridge",
				"":                   "no\n" + head,
			} {
				got := withLogin(w, "no", model)
				if got != want {
					t.Errorf("%s %q: %q, want %q", lang, model, got, want)
				}
				if again := withLogin(w, got, "otro/x"); again != got {
					t.Errorf("%s %q: said twice: %q", lang, model, again)
				}
			}
			if got := withLogin(w, "", "casa/chico"); got != head+" casa" {
				t.Errorf("%s: %q", lang, got)
			}
		}
	})

	t.Run("a rejected change of model is also a notice of its kind", func(t *testing.T) {
		c := open(t, Options{})
		err := c.s.SetModel("casa", "no-existe")
		if err == nil {
			t.Fatal("it was taken")
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		var problem *chat.Problem
		if !errors.As(err, &problem) {
			t.Fatalf("err = %v", err)
		}
		if got := c.notices(); len(got) != 1 || got[0] != es.Error(err) {
			t.Errorf("notices = %q, want %q", got, err)
		}
	})

	t.Run("the extension sets it only while the provider is chosen", func(t *testing.T) {
		node, err := exec.LookPath("node")
		if err != nil {
			t.Skip("sin node")
		}
		v, err := exec.Command(node, "--version").Output()
		if err != nil || version.Compare(strings.TrimPrefix(strings.TrimSpace(string(v)), "v"), "22.19.0") < 0 {
			t.Skipf("node %s no lee TypeScript", v)
		}
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nxy.mts"), string(extensionSource))
		// the only value the extension takes from Pi
		module := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
		writeFile(t, filepath.Join(module, "package.json"), `{"type":"module","main":"index.js"}`)
		writeFile(t, filepath.Join(module, "index.js"), `export const getAgentDir = () => "sin-carpeta";`)
		writeFile(t, filepath.Join(dir, "probar.mjs"), `
const all = {};
(await import("./nxy.mts")).default({
	registerCommand() {},
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on: (name, h) => (all[name] ??= []).push(h),
});
const fire = async (name, event, ctx) => { for (const h of all[name]) await h(event, ctx); };
const handlers = {
	session_start: (event, ctx) => fire("session_start", event, { ui: { setStatus() {} }, ...ctx }),
	model_select: (event) => fire("model_select", event),
};
const seen = [];
const see = () => seen.push(process.env.CLAUDE_CONFIG_DIR ?? null);
for (const before of ["mía", undefined]) {
	if (before === undefined) delete process.env.CLAUDE_CONFIG_DIR;
	else process.env.CLAUDE_CONFIG_DIR = before;
	await handlers.session_start({}, { model: { provider: "otro" } }); see();
	await handlers.model_select({ model: { provider: "claude-bridge" } }); see();
	await handlers.model_select({ model: { provider: "claude-bridge" } }); see();
	await handlers.model_select({ model: { provider: "otro" } }); see();
}
await handlers.session_start({}, { model: { provider: "claude-bridge" } }); see();
console.log(JSON.stringify(seen));
`)
		cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
		cmd.Env = append(os.Environ(), providersVar+"="+providerEnv(os.Getenv("NXY_HOME")))
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		var got []*string
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		mine := "mía"
		want := []*string{&mine, &ownDir, &ownDir, &mine, nil, &ownDir, &ownDir, nil, &ownDir}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("seen = %s", out)
		}
	})
}
