package pi

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

func TestThreshold(t *testing.T) {
	// the fake says it as the extension does, when it starts and on set_model
	with := func(t *testing.T, mode string, o Options) *client {
		o.Env = append(o.Env, fakeModeVar+"="+mode)
		return open(t, o)
	}

	t.Run("the window less the reserve", func(t *testing.T) {
		c := with(t, "umbral", Options{})
		got := c.contextAfter("hola")
		want := chat.ContextUse{Used: number(1234), Window: number(200000), Limit: number(200000 - 16384)}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("context = %+v", got)
		}
		if got := c.contextAfter("sin ventana"); got.Limit != nil {
			t.Errorf("without window: %v", *got.Limit)
		}
	})

	t.Run("of the model in use", func(t *testing.T) {
		c := with(t, "umbral", Options{Model: "anthropic/sonnet"})
		if got := c.contextAfter("hola"); got.Limit == nil || *got.Limit != 200000-20000 {
			t.Errorf("context = %+v", got)
		}
	})

	t.Run("a reserve beyond the window leaves nothing", func(t *testing.T) {
		c := with(t, "umbral enorme", Options{})
		if got := c.contextAfter("hola"); got.Limit == nil || *got.Limit != 0 {
			t.Errorf("context = %+v", got)
		}
	})

	for _, mode := range []string{"umbral apagado", "umbral ajeno", "umbral roto", ""} {
		t.Run("no number with "+mode, func(t *testing.T) {
			c := with(t, mode, Options{})
			if got := c.contextAfter("hola"); got.Limit != nil || got.Window == nil {
				t.Errorf("context = %+v", got)
			}
		})
	}

	t.Run("the extension reads it from Pi", testThresholdExtension)
}

func testThresholdExtension(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sin node")
	}
	v, err := exec.Command(node, "--version").Output()
	if err != nil || version.Compare(strings.TrimPrefix(strings.TrimSpace(string(v)), "v"), "22.19.0") < 0 {
		t.Skipf("node %s no lee TypeScript", v)
	}
	run := func(t *testing.T, exports string) []string {
		t.Helper()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nxy.mts"), string(extensionSource))
		module := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
		writeFile(t, filepath.Join(module, "package.json"), `{"type":"module","main":"index.js"}`)
		writeFile(t, filepath.Join(module, "index.js"), `export const getAgentDir = () => "sin-carpeta";`+exports)
		writeFile(t, filepath.Join(dir, "probar.mjs"), `
const all = {};
(await import("./nxy.mts")).default({
	registerCommand() {},
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on: (name, h) => (all[name] ??= []).push(h),
});
const said = [];
const fire = async (name, event, model, trusted) => {
	const ctx = {
		cwd: "carpeta", model, isProjectTrusted: () => trusted,
		ui: { setStatus: (key, text) => { if (key === "nxy:compaction") said.push(text); } },
	};
	for (const h of all[name]) await h(event, ctx);
};
const one = { provider: "casa", id: "grande" }, two = { provider: "casa", id: "chico" };
await fire("session_start", {}, one, true);
await fire("model_select", { model: two }, two, false);
await fire("session_start", {}, undefined, true);
console.log(JSON.stringify(said));
`)
		out, err := exec.Command(node, filepath.Join(dir, "probar.mjs")).Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Fatalf("%v: %s", err, exit.Stderr)
			}
			t.Fatal(err)
		}
		var got []string
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		return got
	}

	got := run(t, `
export const SettingsManager = {
	create: (cwd, dir, options) => ({
		getCompactionSettings: (model) => ({
			enabled: model.id === "grande",
			reserveTokens: cwd === "carpeta" && dir === "sin-carpeta" && options.projectTrusted ? 1000 : 2000,
		}),
	}),
};`)
	want := []string{
		`{"model":"casa/grande","reserve":1000,"enabled":true}`,
		`{"model":"casa/chico","reserve":2000,"enabled":false}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("said = %q", got)
	}
	for name, exports := range map[string]string{
		"a Pi without it": "",
		"one that fails":  `export const SettingsManager = { create() { throw new Error("roto"); } };`,
	} {
		if got := run(t, exports); len(got) != 0 {
			t.Errorf("%s: said = %q", name, got)
		}
	}
}
