package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/kit"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// freshWait is how long installing for real may take.
const freshWait = 10 * time.Minute

// pathWithout is the PATH without the folders that have any of those programs.
func pathWithout(programs ...string) string {
	var out []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		has := false
		for _, p := range programs {
			for _, ext := range []string{"", ".exe", ".cmd", ".bat"} {
				if _, err := os.Stat(filepath.Join(dir, p+ext)); err == nil {
					has = true
				}
			}
		}
		if !has {
			out = append(out, dir)
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}

// waits is expect for what takes an install.
func (w *shellWorld) waits(text string) {
	w.t.Helper()
	if err := w.s.Expect(text, freshWait); err != nil {
		w.t.Fatal(err)
	}
}

// TestShellFresh is a machine with no Node in the PATH, no Pi and no Claude
// Code: Node, Pi and the bridge are installed for real, from nodejs.org and the
// registry of npm, and no account is signed in to. It only runs on request:
// NXY_FRESH_REAL=1.
func TestShellFresh(t *testing.T) {
	if os.Getenv("NXY_FRESH_REAL") != "1" {
		t.Skip("sólo con NXY_FRESH_REAL=1")
	}
	w := &shellWorld{t: t, home: t.TempDir(), lock: filepath.Join(t.TempDir(), "pi.lock")}
	person := t.TempDir()
	for k, v := range map[string]string{
		"NXY_HOME": w.home, "HOME": person, "USERPROFILE": person,
		"PATH":   pathWithout("node", "pi", "claude"),
		"NXY_PI": "", "NXY_NODE_URL": "", "PI_CODING_AGENT_DIR": "", "ANTHROPIC_API_KEY": "",
	} {
		t.Setenv(k, v)
	}
	for _, program := range []string{"node", "pi", "claude"} {
		if path, err := exec.LookPath(program); err == nil {
			t.Fatalf("%s is still in the PATH: %s", program, path)
		}
	}
	t.Chdir(t.TempDir())
	trustHere(t, w.home)
	tools := filepath.Join(w.home, "shell", "tools")

	w.start("--check")
	w.expect("Node: falta")
	w.expect("Pi: falta")
	w.answer(question, yesKeys)
	w.waits("Proveedor: falta")
	w.ends(1)
	for _, folder := range []string{"node/" + kit.NodeVersion, "pi/" + pi.TestedVersion} {
		if _, err := os.Stat(filepath.Join(tools, filepath.FromSlash(folder))); err != nil {
			t.Fatal(err)
		}
	}

	// the search of the web came with Pi, with its license
	web := filepath.Join(tools, pi.Web.Program, pi.Web.Version, "node_modules", pi.Web.Name)
	for _, file := range []string{pi.Web.Entry, "LICENSE"} {
		if _, err := os.Stat(filepath.Join(web, filepath.FromSlash(file))); err != nil {
			t.Error(err)
		}
	}

	// the list to sign in, of the real Pi, with Claude to be installed
	w.start()
	w.waits("No hay ningún proveedor listo")
	w.expect("Entrar a un proveedor")
	w.showing("Sin entrar")
	time.Sleep(time.Second)
	w.send("claude")
	w.showing("Falta instalar", "claude-bridge")
	time.Sleep(time.Second)
	w.send("\x1b")
	time.Sleep(time.Second)
	w.quit()

	// installed from --check, as installing it from the list signs in right after
	mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"model":"claude-bridge/claude-sonnet-4-5"}}`)
	bridge, _ := pi.AddonOf(pi.Bridge)
	w.start("--check")
	w.waits("Puente de Claude: falta")
	w.expect(bridge.Name + " " + bridge.Version)
	w.answer(question, yesKeys)
	w.waits("Puente de Claude: instalado")
	w.waits("Proveedor: falta")
	w.ends(1)

	spec, err := pi.LoginProgram(pi.Bridge, "browser")
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(tools, spec.Argv[0]); err != nil || !filepath.IsLocal(rel) {
		t.Fatalf("claude is not the copy of the bridge: %s", spec.Argv[0])
	}
	claude := func(args ...string) (int, string) {
		t.Helper()
		ask := spec
		ask.Argv, ask.Keep = append([]string{spec.Argv[0]}, args...), 4096
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		r, err := platform.RunTree(ctx, ask)
		if err != nil {
			t.Fatalf("claude %v: %v", args, err)
		}
		return r.Exit, r.Stdout + r.Stderr
	}
	if code, out := claude("--version"); code != 0 || !regexp.MustCompile(`\d+\.\d+\.\d+`).MatchString(out) {
		t.Errorf("claude --version: %d %q", code, out)
	}
	if code, out := claude("auth", "status"); code == 0 || !regexp.MustCompile(`"loggedIn":\s*false`).MatchString(out) {
		t.Errorf("claude auth status: %d %q", code, out)
	}
}
