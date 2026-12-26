package pi

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// TestBriefRelaunch: every Pi of a conversation is given the same text, after
// Restart and after a crash.
func TestBriefRelaunch(t *testing.T) {
	const text = "lo que sabe la charla\ncon dos renglones"
	c := open(t, Options{Brief: text})
	c.send("hola")
	c.until(ofType(chat.TurnEnded))
	if err := c.s.Restart(); err != nil {
		t.Fatal(err)
	}
	if err := c.s.Ready(); err != nil {
		t.Fatal(err)
	}
	c.send("caete")
	c.until(ofType(chat.TurnEnded))
	c.send("hola")
	var got []string
	for _, e := range c.received() {
		if e.Argv != nil {
			got = append(got, e.Brief)
		}
	}
	if want := []string{text, text, text}; !slices.Equal(got, want) {
		t.Errorf("Pi was given %q", got)
	}
}

// TestBriefSection: the extension puts the text of nxy in the section nxy of the
// prompt, the same in every turn, and breaks nothing when it cannot.
func TestBriefSection(t *testing.T) {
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
	registerCommand() {},
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on: (name, h) => (all[name] ??= []).push(h),
});
const turn = async (event) => {
	for (const h of all.before_agent_start ?? []) {
		if ((await h(event, { cwd: "." })) !== undefined) throw new Error("returned");
	}
	return event.systemPromptOptions?.sections ?? null;
};
const out = [];
for (let i = 0; i < 2; i++) out.push(await turn({ systemPromptOptions: { sections: { otra: "x" } } }));
await turn({});
console.log(JSON.stringify(out));
`)
	for brief, want := range map[string]string{
		"reglas\ny aprendizajes": `{"otra":"x","nxy":"reglas\ny aprendizajes"}`,
		"":                       `{"otra":"x"}`,
	} {
		cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
		cmd.Env = append(os.Environ(), "NXY_BRIEF="+brief)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(out)); got != "["+want+","+want+"]" {
			t.Errorf("NXY_BRIEF=%q: %s", brief, got)
		}
	}
}
