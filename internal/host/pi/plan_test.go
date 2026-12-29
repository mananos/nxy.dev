package pi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The renewals are far away, so that no test goes by the clock.
const (
	fiveReset = 4102444800
	weekReset = 4102876800
)

// unified are headers as the bridge 0.13.4 passed them on.
func unified(five, week string) map[string]string {
	return map[string]string{
		"anthropic-ratelimit-unified-status":               "allowed_warning",
		"anthropic-ratelimit-unified-reset":                "4102876800",
		"anthropic-ratelimit-unified-representative-claim": "seven_day",
		"anthropic-ratelimit-unified-overage-status":       "rejected",
		"anthropic-ratelimit-unified-5h-utilization":       five,
		"anthropic-ratelimit-unified-5h-reset":             "4102444800",
		"anthropic-ratelimit-unified-7d-utilization":       week,
		"anthropic-ratelimit-unified-7d-reset":             "4102876800",
	}
}

func TestPlanLimits(t *testing.T) {
	record := func(r map[string]any) string {
		b, _ := json.Marshal(r)
		return string(b)
	}
	status := func(provider string, headers map[string]string) string {
		told, _ := json.Marshal(map[string]any{"provider": provider, "headers": headers})
		return record(map[string]any{"type": "extension_ui_request", "id": "l", "method": "setStatus",
			"statusKey": "nxy:limites", "statusText": string(told)})
	}
	warning := func(percent, window string) string {
		return record(map[string]any{"type": "extension_ui_request", "id": "n", "method": "notify",
			"notifyType": "warning", "message": "Claude rate limit warning: " + percent + "% used (" + window + ")"})
	}
	start := func(t *testing.T, lang string) *client {
		return open(t, Options{Words: words.New(lang), Env: []string{fakeModeVar + "=solo puente"}})
	}
	turn := func(c *client, records ...string) {
		message, _ := json.Marshal(records)
		c.send("registros " + string(message))
		c.until(ofType(chat.TurnEnded))
	}
	notices := func(c *client) []string {
		var out []string
		for _, e := range c.events {
			if e.Type == chat.Notice && e.Level != "note" {
				out = append(out, e.Text)
			}
		}
		return out
	}
	window := func(t *testing.T, c *client, name string) chat.LimitWindow {
		t.Helper()
		if c.chat.Limits != nil {
			for _, w := range c.chat.Limits.Windows {
				if w.Window == name {
					return w
				}
			}
		}
		t.Fatalf("no window %s: %+v", name, c.chat.Limits)
		return chat.LimitWindow{}
	}
	shows := func(t *testing.T, w chat.LimitWindow, percent int, resets int64) {
		t.Helper()
		if w.Percent == nil || *w.Percent != percent || w.Resets == nil || w.Resets.Unix() != resets {
			t.Errorf("%s = %v %v, want %d %d", w.Window, w.Percent, w.Resets, percent, resets)
		}
	}

	for _, l := range []struct{ lang, near, bridge string }{
		{"es", "Llevás el 81 % del límite semanal. Se renueva ", "Llevás usado el 81 % del límite semanal."},
		{"en", "You've used 81% of the weekly limit. It resets ", "You've used 81% of the weekly limit."},
	} {
		t.Run(l.lang, func(t *testing.T) {
			when := words.New(l.lang).At(time.Now(), time.Unix(weekReset, 0))
			one := func(t *testing.T, c *client, want string) {
				t.Helper()
				if got := notices(c); len(got) != 1 || got[0] != want {
					t.Errorf("notices = %q, want %q", got, want)
				}
			}
			real := status("claude-bridge", unified("0.43", "0.81"))

			// kept between turns, said once, and only the new notice
			c := start(t, l.lang)
			turn(c, real, warning("81", "seven_day"), real)
			turn(c, warning("81", "seven_day"))
			turn(c)
			one(t, c, l.near+when+".")
			if got := c.count(chat.Limits); got != 1 {
				t.Errorf("%d events of limits", got)
			}
			if c.chat.Limits.Provider != "claude-bridge" || len(c.chat.Limits.Windows) != 2 {
				t.Fatalf("limits = %+v", c.chat.Limits)
			}
			shows(t, window(t, c, chat.WindowFiveHours), 43, fiveReset)
			shows(t, window(t, c, chat.WindowWeek), 81, weekReset)

			// the notice of the bridge before the headers
			c = start(t, l.lang)
			turn(c, warning("81", "seven_day_overage_included"), real)
			one(t, c, l.near+when+".")

			// only the bridge: its own, once
			c = start(t, l.lang)
			turn(c, warning("81", "seven_day"))
			turn(c, warning("82", "seven_day"))
			turn(c, real)
			one(t, c, l.bridge)
		})
	}

	t.Run("weird values", func(t *testing.T) {
		for _, odd := range []string{"", "mucho", "1.5", "-0.1", "NaN", "+Inf"} {
			c := start(t, "es")
			turn(c, status("claude-bridge", unified(odd, "0.5")))
			if w := window(t, c, chat.WindowFiveHours); w.Percent != nil {
				t.Errorf("%q: percent = %d", odd, *w.Percent)
			}
			shows(t, window(t, c, chat.WindowWeek), 50, weekReset)
		}
		for _, odd := range []string{"", "mañana", "1000000000", "-1"} {
			headers := unified("0.9", "0.5")
			headers["anthropic-ratelimit-unified-5h-reset"] = odd
			c := start(t, "es")
			turn(c, status("claude-bridge", headers))
			if w := window(t, c, chat.WindowFiveHours); w.Resets != nil {
				t.Errorf("%q: resets = %v", odd, w.Resets)
			}
			shows(t, window(t, c, chat.WindowWeek), 50, weekReset)
			if got := notices(c); len(got) != 0 {
				t.Errorf("%q: notices = %q", odd, got)
			}
		}
	})

	t.Run("what did not come is kept", func(t *testing.T) {
		c := start(t, "es")
		turn(c, status("claude-bridge", unified("0.43", "0.5")))
		turn(c, status("claude-bridge", map[string]string{
			"anthropic-ratelimit-unified-5h-utilization": "0.6",
			"anthropic-ratelimit-unified-5h-reset":       "4102444800"}))
		turn(c, status("claude-bridge", map[string]string{"anthropic-ratelimit-unified-status": "allowed"}))
		shows(t, window(t, c, chat.WindowFiveHours), 60, fiveReset)
		shows(t, window(t, c, chat.WindowWeek), 50, weekReset)
	})

	t.Run("providers", func(t *testing.T) {
		c := start(t, "es")
		turn(c, status("openrouter", unified("0.9", "0.9")), status("claude-bridge", nil))
		if c.chat.Limits != nil || len(notices(c)) != 0 {
			t.Errorf("limits = %+v, notices = %q", c.chat.Limits, notices(c))
		}
		turn(c, status("anthropic", unified("0.1", "0.2")))
		if c.chat.Limits == nil || c.chat.Limits.Provider != "anthropic" {
			t.Errorf("limits = %+v", c.chat.Limits)
		}

		var named map[string][]string
		if err := json.Unmarshal([]byte(limitsEnv()), &named); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"claude-bridge", "anthropic"} {
			got := strings.Join(named[p], " ")
			if len(named[p]) != 4 || strings.Contains(got, "overage") || !strings.Contains(got, "7d-reset") {
				t.Errorf("%s: headers = %q", p, got)
			}
		}
		if len(named) != 2 {
			t.Errorf("named = %v", named)
		}
	})

	t.Run("once until it renews", func(t *testing.T) {
		s := &Session{}
		now := time.Unix(1_000_000, 0)
		got := []bool{
			s.firstWarning("five_hour", now, now.Add(time.Hour)),
			s.firstWarning("five_hour", now.Add(time.Minute), now.Add(time.Hour)),
			s.firstWarning("seven_day", now, now.Add(time.Hour)),
			s.firstWarning("five_hour", now.Add(2*time.Hour), now.Add(3*time.Hour)),
		}
		if want := [4]bool{true, false, true, true}; [4]bool(got) != want {
			t.Errorf("first = %v", got)
		}
	})

	t.Run("the extension sends what nxy named, when it changes", testLimitsExtension)
}

func testLimitsExtension(t *testing.T) {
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
const out = [];
const headers = (use) => ({ "anthropic-ratelimit-unified-5h-utilization": use, "set-cookie": "secreto" });
const answered = async (provider, headers, setStatus = (key, text) => out.push([key, JSON.parse(text)])) => {
	for (const h of all.after_provider_response ?? []) {
		if ((await h({ status: 200, headers }, { model: provider && { provider }, ui: { setStatus } })) !== undefined)
			throw new Error("returned");
	}
};
await answered("claude-bridge", headers("0.4"));
await answered("claude-bridge", headers("0.4"));
await answered("claude-bridge", {});
await answered("claude-bridge", undefined);
await answered("openrouter", headers("0.9"));
await answered(undefined, headers("0.9"));
await answered("claude-bridge", headers("0.5"), () => { throw new Error("gone"); });
await answered("claude-bridge", headers("0.5"));
console.log(JSON.stringify(out));
`)
	cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
	cmd.Env = append(os.Environ(), limitsVar+"="+limitsEnv(), "NXY_TOOLS=[]", "NXY_WEB=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	sent := func(use string) string {
		return `["nxy:limites",{"provider":"claude-bridge","headers":{"anthropic-ratelimit-unified-5h-utilization":"` + use + `"}}]`
	}
	if got, want := strings.TrimSpace(string(out)), "["+sent("0.4")+","+sent("0.5")+"]"; got != want {
		t.Errorf("sent = %s\nwant %s", got, want)
	}
}
