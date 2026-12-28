package pi

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// webCopy installs the copy of nxy of the search of the web, in a folder of nxy
// of its own, with a Pi of the person that does not have it. It returns the file
// Pi would load.
func webCopy(t *testing.T) (home, agent, entry string) {
	t.Helper()
	home, agent = t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	pkg := filepath.Join(home, "shell", "tools", Web.Program, Web.Version, "node_modules", Web.Name)
	entry = filepath.Join(pkg, filepath.FromSlash(Web.Entry))
	mustFile(t, filepath.Join(pkg, "package.json"), `{"version":"`+Web.Version+`"}`)
	mustFile(t, entry, "export default () => {}\n")
	return home, agent, entry
}

func mustFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// launched is how the fake Pi was started.
func launched(t *testing.T, o Options) (start fakeEntry, extensions []string, excluded string) {
	t.Helper()
	c := open(t, o)
	c.send("hola")
	for _, e := range c.received() {
		if e.Argv != nil {
			start = e
		}
	}
	for i, a := range start.Argv {
		switch {
		case i+1 >= len(start.Argv):
		case a == "--extension":
			extensions = append(extensions, start.Argv[i+1])
		case a == "--exclude-tools":
			excluded = start.Argv[i+1]
		}
	}
	return start, extensions, excluded
}

func TestWebExtension(t *testing.T) {
	const tools = "web_enable,web_search,fetch_content,get_search_content,source_check"

	t.Run("the copy of nxy is loaded from the wrapper, after the permissions", func(t *testing.T) {
		home, _, entry := webCopy(t)
		start, extensions, excluded := launched(t, Options{})
		if len(extensions) != 2 || filepath.Base(extensions[0]) != "nxy.ts" || filepath.Base(extensions[1]) != "web.ts" {
			t.Fatalf("extensions = %q", extensions)
		}
		if got, err := os.ReadFile(extensions[1]); err != nil || !bytes.Equal(got, webSource) {
			t.Errorf("wrapper: %v", err)
		}
		if start.WebEntry != entry || start.WebCache != filepath.Join(home, "shell", "web-cache") || start.WebOff != "" || excluded != "" {
			t.Errorf("entry %q, cache %q, off %q, excluded %q", start.WebEntry, start.WebCache, start.WebOff, excluded)
		}
		// nothing that changes the searchers or turns the cookies on
		if start.Cookies != "" || start.Retrieval != "" {
			t.Errorf("cookies %q, retrieval %q", start.Cookies, start.Retrieval)
		}
	})

	t.Run("turned off, also for the copy of the person", func(t *testing.T) {
		_, agent, _ := webCopy(t)
		for _, settings := range []string{`{}`, `{"packages":["npm:pi-web-access"]}`} {
			mustFile(t, filepath.Join(agent, "settings.json"), settings)
			start, extensions, excluded := launched(t, Options{NoWeb: true})
			if len(extensions) != 1 || start.WebOff != "off" || start.WebEntry != "" || excluded != tools {
				t.Errorf("%s: extensions %q, off %q, excluded %q", settings, extensions, start.WebOff, excluded)
			}
		}
	})

	t.Run("not twice, and not without one", func(t *testing.T) {
		_, agent, _ := webCopy(t)
		mustFile(t, filepath.Join(agent, "settings.json"), `{"packages":["npm:pi-web-access@0.1.0"]}`)
		if _, extensions, excluded := launched(t, Options{}); len(extensions) != 1 || excluded != "" {
			t.Errorf("with the one of the person: %q, %q", extensions, excluded)
		}
		t.Setenv("NXY_HOME", t.TempDir())
		t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
		if _, extensions, _ := launched(t, Options{}); len(extensions) != 1 {
			t.Errorf("without a copy: %q", extensions)
		}
	})

	t.Run("that it did not load is said once, in the language", func(t *testing.T) {
		for _, l := range []struct{ lang, says string }{
			{"es", "No se pudo cargar la búsqueda en la web"},
			{"en", "The web search could not be loaded"},
		} {
			c := open(t, Options{Words: words.New(l.lang), Env: []string{fakeModeVar + "=web rota"}})
			c.send("hola")
			c.until(ofType(chat.TurnEnded))
			if err := c.s.Restart(); err != nil {
				t.Fatal(err)
			}
			c.send("hola")
			c.until(ofType(chat.TurnEnded))
			var said []string
			for _, text := range c.told() {
				if strings.Contains(text, l.says) {
					said = append(said, text)
				}
			}
			if len(said) != 1 || !strings.Contains(said[0], "Cannot find module 'x'") || !strings.Contains(said[0], "nxy shell --check") {
				t.Errorf("%s: %q in %q", l.lang, said, c.told())
			}
		}
	})

	t.Run("the wrapper registers it whole and survives it", testWebWrapper)
}

// testWebWrapper runs web.ts with node, against a Pi and packages of its own.
func testWebWrapper(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "web.ts"), string(webSource))
	mustFile(t, filepath.Join(dir, "package.json"), `{"type":"module"}`)
	// as the package does: its notice of version is said only with a screen
	mustFile(t, filepath.Join(dir, "good.mjs"), `export default (pi) => {
	for (const name of ["web_search", "fetch_content", "get_search_content", "source_check"]) pi.registerTool({ name });
	const off = pi.on("session_start", (_event, ctx) => { if (ctx.hasUI) pi.seen("notice"); pi.seen(ctx.name()); });
	pi.seen(typeof off);
	pi.on("before_agent_start", (_event, ctx) => { pi.seen("hasUI " + ctx.hasUI); });
};`)
	mustFile(t, filepath.Join(dir, "bad.mjs"), "throw new Error('roto\\nsecond line')\n")
	mustFile(t, filepath.Join(dir, "drive.mjs"), `import { pathToFileURL } from "node:url";
const wrapper = (await import("./web.ts")).default;
const out = { tools: [], seen: [], status: [] };
const handlers = {};
const pi = {
	on: (name, handler) => { (handlers[name] ??= []).push(handler); return () => {}; },
	registerTool: (tool) => out.tools.push(tool.name),
	seen: (what) => out.seen.push(what),
};
process.env.NXY_WEB_ENTRY = pathToFileURL(process.argv[2]).href;
await wrapper(pi);
const ctx = { hasUI: true, name: () => "ctx", ui: { setStatus: (key, text) => out.status.push([key, text]) } };
for (const name of ["session_start", "before_agent_start"]) for (const handler of handlers[name] ?? []) await handler({}, ctx);
console.log(JSON.stringify(out));
`)
	type run struct {
		Tools, Seen []string
		Status      [][]string
	}
	drive := func(entry string) (got run) {
		cmd := exec.Command(node, "drive.mjs", entry)
		cmd.Dir = dir
		var errs bytes.Buffer
		cmd.Stderr = &errs
		out, err := cmd.Output()
		if err != nil {
			if strings.Contains(errs.String(), "ERR_UNKNOWN_FILE_EXTENSION") {
				t.Skip("this node does not run TypeScript")
			}
			t.Fatalf("%v: %s", err, errs.String())
		}
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	got := drive(filepath.Join(dir, "good.mjs"))
	if !slices.Equal(got.Tools, []string{"web_search", "fetch_content", "get_search_content", "source_check"}) ||
		!slices.Equal(got.Seen, []string{"function", "ctx", "hasUI true"}) || len(got.Status) != 0 {
		t.Errorf("good: %+v", got)
	}
	got = drive(filepath.Join(dir, "bad.mjs"))
	if len(got.Status) != 1 || !slices.Equal(got.Status[0], []string{"nxy:web", "roto"}) {
		t.Errorf("bad: %+v", got)
	}
}

// TestWebReview checks who turns on the page of review of the search: only the
// person, in their configuration, never the model, and never without a terminal,
// where nobody can answer it.
func TestWebReview(t *testing.T) {
	webCopy(t)
	for unattended, want := range map[bool]string{false: "NXY_WEB_REVIEW=", true: "NXY_WEB_REVIEW=off"} {
		s := &Session{opts: Options{Unattended: unattended}, home: t.TempDir()}
		if _, env := s.webLaunch(); !slices.Contains(env, want) {
			t.Errorf("unattended %v: %v", unattended, env)
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "nxy.ts"), string(extensionSource))
	mustFile(t, filepath.Join(dir, "package.json"), `{"type":"module"}`)
	sdk := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
	mustFile(t, filepath.Join(sdk, "package.json"), `{"type":"module","main":"index.js"}`)
	mustFile(t, filepath.Join(sdk, "index.js"), "export const getAgentDir = () => \"\";\n")
	mustFile(t, filepath.Join(dir, "drive.mjs"), `import { writeFileSync, rmSync } from "node:fs";
import { join } from "node:path";
const extension = (await import("./nxy.ts")).default;
const handlers = {};
const path = "/x/node_modules/pi-web-access/dist/index.js";
const pi = {
	on: (name, handler) => { (handlers[name] ??= []).push(handler); },
	registerTool: () => {},
	registerCommand: () => {},
	getAllTools: () => ["web_search"].map((name) => ({ name, sourceInfo: { source: "npm", path } })),
};
extension(pi);
const file = join(process.env.PI_CODING_AGENT_DIR, "web-search.json");
const out = [];
for (const one of JSON.parse(process.argv[2])) {
	if (one.config === undefined) rmSync(file, { force: true });
	else writeFileSync(file, typeof one.config === "string" ? one.config : JSON.stringify(one.config));
	const event = { toolCallId: "c", toolName: "web_search", input: { ...one.input } };
	const ctx = { cwd: ".", ui: { input: async () => JSON.stringify({ allow: true }) } };
	await handlers.tool_call[0](event, ctx);
	out.push(event.input.workflow ?? "");
}
console.log(JSON.stringify(out));
`)
	drive := func(review string, ones []map[string]any) (got []string) {
		arg, _ := json.Marshal(ones)
		cmd := exec.Command(node, "drive.mjs", string(arg))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PI_CODING_AGENT_DIR="+t.TempDir(), "NXY_WORDS={}", "NXY_WEB=",
			"NXY_WEB_REVIEW="+review, "NXY_PROVIDERS=", "NXY_TOOLS=")
		var errs bytes.Buffer
		cmd.Stderr = &errs
		out, err := cmd.Output()
		if err != nil {
			if strings.Contains(errs.String(), "ERR_UNKNOWN_FILE_EXTENSION") {
				t.Skip("this node does not run TypeScript")
			}
			t.Fatalf("%v: %s", err, errs.String())
		}
		if err := json.Unmarshal(out, &got); err != nil || len(got) != len(ones) {
			t.Fatalf("%v: %s", err, out)
		}
		return got
	}
	asks := map[string]any{"workflow": "summary-review"}
	ones := []map[string]any{
		{"input": asks}, // off from the factory
		{"input": asks, "config": map[string]any{"workflow": "summary-review"}},
		{"config": map[string]any{"workflow": "Auto-Summary"}},
		{"input": asks, "config": "{"},
	}
	// with a terminal what the person configured is what counts: nothing is said
	if got := drive("", ones); !slices.Equal(got, []string{"", "", "", ""}) {
		t.Errorf("with a terminal: %q", got)
	}
	// without it no page is opened, and a summary without a page stays
	if got := drive("off", ones); !slices.Equal(got, []string{"none", "none", "", "none"}) {
		t.Errorf("without a terminal: %q", got)
	}
}
