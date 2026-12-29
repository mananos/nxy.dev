package pi

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/pricing"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestEstimate: a cost the provider does not tell is estimated from a price that
// is known, never invented, and with a plan there is no price at all.
func TestEstimate(t *testing.T) {
	record := func(r map[string]any) string {
		b, _ := json.Marshal(r)
		return string(b)
	}
	told := func(model string, more map[string]any) string {
		status := map[string]any{"model": model}
		for k, v := range more {
			status[k] = v
		}
		b, _ := json.Marshal(status)
		return record(map[string]any{"type": "extension_ui_request", "id": "p", "method": "setStatus",
			"statusKey": "nxy:precio", "statusText": string(b)})
	}
	message := func(model, answered string, cost float64) string {
		provider, id, _ := strings.Cut(model, "/")
		return record(map[string]any{"type": "message_end", "message": map[string]any{
			"role": "assistant", "content": []any{}, "stopReason": "stop", "api": "openai-completions",
			"provider": provider, "model": id, "responseModel": answered,
			"usage": map[string]any{"input": 1000, "output": 100, "cacheRead": 2000, "cacheWrite": 300,
				"cost": map[string]any{"total": cost}}}})
	}
	// spent runs a turn with those records and returns what its last call spent
	spent := func(t *testing.T, records ...string) chat.Spend {
		t.Helper()
		c := open(t, Options{Words: words.New("es")})
		b, _ := json.Marshal(records)
		c.send("registros " + string(b))
		c.until(ofType(chat.TurnEnded))
		var out *chat.Spend
		for _, e := range c.events {
			if e.Type == chat.Usage {
				out = e.Usage
			}
		}
		if out == nil {
			t.Fatalf("no spend: %+v", c.events)
		}
		return *out
	}
	estimated := func(t *testing.T, got chat.Spend, want float64) {
		t.Helper()
		if got.Cost == nil || math.Abs(*got.Cost-want) > 1e-12 || !got.Estimated || got.Plan {
			t.Errorf("spend = %+v, cost %v, want %v estimated", got, got.Cost, want)
		}
	}
	noPrice := func(t *testing.T, got chat.Spend, plan bool) {
		t.Helper()
		if got.Cost != nil || got.Estimated || got.Plan != plan {
			t.Errorf("spend = %+v, cost %v, plan %v", got, got.Cost, plan)
		}
	}
	table := func(t *testing.T, model string) float64 {
		t.Helper()
		cost, ok := pricing.CostFor(model, pricing.Usage{Input: 1000, Output: 100, CacheRead: 2000, CacheWrite5m: 300}, nil)
		if !ok {
			t.Fatalf("no price for %s", model)
		}
		return cost
	}
	price := map[string]any{"price": map[string]any{"input": 2, "output": 10, "cacheRead": 0.2, "cacheWrite": 2.5}}

	t.Run("claude by the table, also through openrouter", func(t *testing.T) {
		estimated(t, spent(t, message("openrouter/anthropic/claude-sonnet-4.5", "", 0)), table(t, "claude-sonnet-4-5"))
		estimated(t, spent(t, message("casa/claude-haiku-4-5", "", 0)), table(t, "claude-haiku-4-5"))
	})
	t.Run("the model that answered", func(t *testing.T) {
		estimated(t, spent(t, message("openrouter/auto", "anthropic/claude-opus-4.6", 0)), table(t, "claude-opus-4-6"))
	})
	t.Run("the price the extension told", func(t *testing.T) {
		estimated(t, spent(t, told("casa/grande", price), message("casa/grande", "", 0)), 0.00415)
		// it is of that model only
		noPrice(t, spent(t, told("casa/grande", price), message("casa/otro", "", 0)), false)
		noPrice(t, spent(t, told("casa/grande", price), message("casa/grande", "distinto", 0)), false)
	})
	t.Run("never invented", func(t *testing.T) {
		noPrice(t, spent(t, message("casa/opus", "", 0)), false)
		noPrice(t, spent(t, told("casa/claude-sonnet-4-5", map[string]any{"free": true}), message("casa/claude-sonnet-4-5", "", 0)), false)
		noPrice(t, spent(t, message("openrouter/anthropic/claude-sonnet-4.5:free", "", 0)), false)
	})
	t.Run("a cost that was told stays", func(t *testing.T) {
		got := spent(t, told("casa/grande", price), message("casa/grande", "", 0.75))
		if got.Cost == nil || *got.Cost != 0.75 || got.Estimated || got.Plan {
			t.Errorf("spend = %+v", got)
		}
	})
	t.Run("a plan has no price", func(t *testing.T) {
		noPrice(t, spent(t, message("claude-bridge/claude-opus-5", "", 0.75)), true)
		plan := map[string]any{"plan": true}
		noPrice(t, spent(t, told("anthropic/claude-opus-5", plan), message("anthropic/claude-opus-5", "", 0.75)), true)
		// another model of the same account
		noPrice(t, spent(t, told("anthropic/claude-opus-5", plan), message("anthropic/claude-haiku-4-5", "", 0)), true)
		// a summary does not say which model made it
		noPrice(t, spent(t, told("anthropic/claude-opus-5", plan),
			record(map[string]any{"type": "compaction_end", "result": map[string]any{"summary": "s",
				"usage": map[string]any{"input": 10, "output": 5, "cost": map[string]any{"total": 0.5}}}})), true)
	})
	t.Run("what a review spent", func(t *testing.T) {
		c, _ := reviewing(t, Options{})
		b, _ := json.Marshal([]string{told("anthropic/opus", map[string]any{"plan": true})})
		c.send("registros " + string(b))
		c.until(ofType(chat.TurnEnded))
		c.runCall("bash", bashInput("go test ./..."))
		r := c.chat.Reviewing
		if r == nil || r.Cost != nil || !r.Plan || r.Partial {
			t.Errorf("reviewing = %+v", r)
		}
	})
	t.Run("the extension tells the plan and the price", testPriceExtension)
}

func testPriceExtension(t *testing.T) {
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
	module := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
	writeFile(t, filepath.Join(module, "package.json"), `{"type":"module","main":"index.js"}`)
	writeFile(t, filepath.Join(module, "index.js"), `export const getAgentDir = () => "sin-carpeta";`)
	writeFile(t, filepath.Join(dir, "probar.mjs"), `
const all = {};
(await import("./nxy.mts")).default({
	registerTool() {},
	registerCommand() {},
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on: (name, h) => (all[name] ??= []).push(h),
});
const model = (provider, id, input, baseUrl = "https://api.example.com/v1") =>
	({ provider, id, baseUrl, cost: { input, output: input * 5, cacheRead: input / 10, cacheWrite: input } });
const known = [model("otro", "gpt-x", 0), model("openai", "gpt-x", 3), model("openai", "local", 3), model("openai", "gratis", 3)];
const out = [];
const chosen = [
	model("openrouter", "openai/gpt-x", 0),
	model("casa", "local", 0, "http://localhost:11434/v1"),
	model("casa", "local", 0, "http://192.168.0.10/v1"),
	model("openrouter", "openai/gratis:free", 0),
	model("casa", "desconocido", 0),
	model("anthropic", "opus", 5),
	model("openai", "gpt-x", 3),
];
for (const m of chosen) {
	const ctx = {
		model: m,
		modelRegistry: { getAll: () => known, isUsingOAuth: (one) => one.provider === "anthropic" },
		ui: { setStatus: (key, text) => key === "nxy:precio" && out.push(JSON.parse(text)) },
	};
	for (const h of all.model_select) await h({ model: m }, ctx);
}
console.log(JSON.stringify(out));
`)
	cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
	cmd.Env = append(os.Environ(), "NXY_TOOLS=[]", "NXY_WEB=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var got []priceTold
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, _ := json.Marshal(got)
	want, _ := json.Marshal([]priceTold{
		{Model: "openrouter/openai/gpt-x", Price: &tokenPrice{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3}},
		{Model: "casa/local", Free: true},
		{Model: "casa/local", Free: true},
		{Model: "openrouter/openai/gratis:free", Free: true},
		{Model: "casa/desconocido"},
		{Model: "anthropic/opus", Plan: true},
		{Model: "openai/gpt-x"},
	})
	if string(b) != string(want) {
		t.Errorf("told = %s\nwant %s", b, want)
	}
}
