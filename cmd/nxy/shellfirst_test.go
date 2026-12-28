package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/kit"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// bareWorld is a machine without node nor Pi: an empty PATH, and a server of a
// Node that is this binary, whose npm leaves a fake Pi.
type bareWorld struct {
	*shellWorld
	person, path string // the folder of the person and the one of their PATH
	tools        string
	asked        atomic.Int32
	cut          atomic.Bool
}

func newBareWorld(t *testing.T) *bareWorld {
	t.Helper()
	w := &bareWorld{shellWorld: &shellWorld{t: t, home: t.TempDir()}, person: t.TempDir(), path: t.TempDir()}
	w.tools = filepath.Join(w.home, "shell", "tools")
	w.lock = filepath.Join(t.TempDir(), "pi.lock")
	name, archive := nodeArchive(t)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.asked.Add(1)
		rw.Header().Set("Content-Length", fmt.Sprint(len(archive)))
		body := archive
		if w.cut.Load() {
			body = body[:len(body)/2]
		}
		_, _ = rw.Write(body)
	}))
	t.Cleanup(server.Close)
	for k, v := range map[string]string{
		"NXY_HOME": w.home, "HOME": w.person, "USERPROFILE": w.person,
		"PATH": w.path, "NXY_PI": "", "NXY_NODE_URL": server.URL,
		shellTestVar: "1", fakeStoreVar: t.TempDir(), fakePiLockVar: w.lock,
		fakeSumVar: name + " " + fmt.Sprintf("%x", sha256.Sum256(archive)),
	} {
		t.Setenv(k, v)
	}
	t.Chdir(t.TempDir())
	trustHere(t, w.home)
	return w
}

// nodeArchive is what nodejs.org publishes for this system, with this binary as
// node.
func nodeArchive(t *testing.T) (string, []byte) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	system, ext, node, npm := runtime.GOOS, ".tar.gz", "bin/node", "lib/node_modules/npm/bin/npm-cli.js"
	if system == "windows" {
		system, ext, node, npm = "win", ".zip", "node.exe", "node_modules/npm/bin/npm-cli.js"
	}
	top := "node-v" + kit.NodeVersion + "-" + system + "-" + arch
	files := map[string][]byte{top + "/" + node: program, top + "/" + npm: []byte("npm")}
	var b bytes.Buffer
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if ext == ".zip" {
		z := zip.NewWriter(&b)
		for name, content := range files {
			h := &zip.FileHeader{Name: name, Method: zip.Store}
			h.SetMode(0o755)
			f, err := z.CreateHeader(h)
			check(err)
			_, err = f.Write(content)
			check(err)
		}
		check(z.Close())
		return top + ext, b.Bytes()
	}
	g, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	w := tar.NewWriter(g)
	for name, content := range files {
		check(w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}))
		_, err := w.Write(content)
		check(err)
	}
	check(w.Close())
	check(g.Close())
	return top + ext, b.Bytes()
}

// files lists what is under dir, but for the locks.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && path != dir && d.Name() != "lock" {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// ends waits for the program to leave with that code.
func (w *shellWorld) ends(code int) {
	w.t.Helper()
	if got, err := w.s.Wait(time.Minute); err != nil || got != code {
		w.t.Fatalf("exit %d, %v; want %d\n%s", got, err, code, w.s.Output())
	}
}

// untouched checks that nothing of the person changed.
func (w *bareWorld) untouched() {
	w.t.Helper()
	for _, dir := range []string{w.person, w.path} {
		if got := files(w.t, dir); len(got) > 0 {
			w.t.Errorf("of the person: %v", got)
		}
	}
}

// installed are the versions in the tools of nxy, and nothing half done.
func (w *bareWorld) installed(want ...string) {
	w.t.Helper()
	var got []string
	entries, _ := os.ReadDir(w.tools)
	for _, e := range entries {
		if e.Name() == "lock" {
			continue
		}
		versions, _ := os.ReadDir(filepath.Join(w.tools, e.Name()))
		if len(versions) == 0 {
			got = append(got, e.Name())
		}
		for _, v := range versions {
			got = append(got, e.Name()+"/"+v.Name())
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		w.t.Errorf("tools: %v, want %v", got, want)
	}
}

// forget empties the list of the runs of the fake programs.
func (w *shellWorld) forget() {
	w.t.Helper()
	if err := os.Remove(fakeStore(fakeCallsFile)); err != nil && !os.IsNotExist(err) {
		w.t.Fatal(err)
	}
}

const (
	question = "¿Instalo?"
	// from the no, which is marked, to the yes
	yesKeys    = "\x1b[A\r"
	byHandText = "a mano"
	// the bridge nxy installs
	bridgeTested = "0.13.4"
	// the search of the web nxy installs
	webTested = "0.49.0"
)

var (
	bothNew = []string{"node/" + kit.NodeVersion, "pi/" + pi.TestedVersion, "web-access/" + webTested}
	onlyNew = []string{"node/" + kit.NodeVersion}
)

func TestShellFirst(t *testing.T) {
	t.Run("anything but a yes changes nothing", func(t *testing.T) {
		// Enter alone and Esc are a no, and letters do nothing
		for _, answer := range []string{"\r", "\x1b", "s\r", "yes\r"} {
			w := newBareWorld(t)
			w.start()
			w.expect("Node: falta")
			w.expect("Pi: falta")
			w.expect("Node " + kit.NodeVersion + ", unos")
			w.expect("Pi " + pi.TestedVersion + ", unos")
			w.expect("registry.npmjs.org")
			w.showing(question)
			if _, err := os.Stat(w.tools); err == nil || w.asked.Load() != 0 {
				t.Fatalf("it did something before the answer: %d downloads", w.asked.Load())
			}
			w.answer(question, answer)
			w.expect(byHandText)
			w.expect("@" + pi.TestedVersion)
			w.ends(1)
			if _, err := os.Stat(w.tools); err == nil || w.asked.Load() != 0 {
				t.Fatalf("%q installed: %d downloads", answer, w.asked.Load())
			}
			w.untouched()
		}
	})

	t.Run("a failure, again, and then nothing new", func(t *testing.T) {
		w := newBareWorld(t)
		t.Setenv(fakeNoModelsVar, "1")

		w.cut.Store(true)
		w.start()
		w.answer(question, yesKeys)
		w.expect("La descarga no se completó")
		w.expect("reintentar")
		w.ends(1)
		w.installed()

		w.cut.Store(false)
		t.Setenv(fakeNPMVar, "fail")
		w.start()
		w.answer(question, yesKeys)
		w.expect("npm no pudo instalar")
		w.ends(1)
		w.installed(onlyNew...)

		t.Setenv(fakeNPMVar, "")
		asked := w.asked.Load()
		w.start()
		w.expect("Pi: falta")
		w.answer(question, yesKeys)
		// the list to sign in, with no provider chosen by nxy
		w.expect("No hay ningún proveedor listo")
		w.expect("Entrar a un proveedor")
		time.Sleep(500 * time.Millisecond)
		w.send("\x1b")
		time.Sleep(500 * time.Millisecond)
		w.quit()
		if w.asked.Load() != asked {
			t.Errorf("Node was downloaded again")
		}
		w.installed(bothNew...)
		w.untouched()

		t.Setenv(fakeNoModelsVar, "")
		w.forget()
		w.open()
		w.quit()
		for _, text := range []string{question, "falta", "Instalando", "Bajando"} {
			if strings.Contains(w.s.Output(), text) {
				t.Errorf("says %q:\n%s", text, w.s.Output())
			}
		}
		if n := len(w.calls("pi")); n != 1 || len(w.calls("node"))+len(w.calls("npm")) != 0 || w.asked.Load() != asked {
			t.Errorf("%d runs of Pi, %d of node, %d of npm", n, len(w.calls("node")), len(w.calls("npm")))
		}
	})

	t.Run("Ctrl+C while installing", func(t *testing.T) {
		enableCtrlC()
		w := newBareWorld(t)
		t.Setenv(fakeNPMVar, "wait")
		w.start()
		w.answer(question, yesKeys)
		if !fakeAppears(fakeNPMMark) {
			t.Fatalf("npm did not start:\n%s", w.s.Output())
		}
		time.Sleep(time.Second)
		w.send("\x03")
		w.expect("Cancelado")
		w.ends(1)
		w.installed(onlyNew...)

		t.Setenv(fakeNPMVar, "")
		w.start()
		w.answer(question, yesKeys)
		w.expect("Uno")
		w.quit()
		w.installed(bothNew...)
	})

	t.Run("an old node is left alone", func(t *testing.T) {
		w := newBareWorld(t)
		node := filepath.Join(w.path, "node")
		if runtime.GOOS == "windows" {
			node += ".exe"
		}
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Link(self, node); err != nil {
			copyExecutable(t, self, node)
		}
		mustWrite(t, filepath.Join(w.path, "version"), "18.0.0")
		mine := files(t, w.path)

		w.start()
		w.expect("Node 18.0.0: es viejo")
		w.expect("Pi: falta")
		w.answer(question, yesKeys)
		w.expect("Uno")
		w.quit()
		w.installed(bothNew...)
		if got := files(t, w.path); !slices.Equal(got, mine) {
			t.Errorf("of the person: %v", got)
		}

		// with a Pi of theirs, only Node is missing
		w = newBareWorld(t)
		root := t.TempDir()
		cli := filepath.Join(root, "dist", "bundle", "cli.js")
		mustWrite(t, cli, "")
		mustWrite(t, filepath.Join(root, "package.json"), `{"version":"`+pi.TestedVersion+`","engines":{"node":">=22.19.0"}}`)
		t.Setenv("NXY_PI", cli)
		w.start()
		w.expect("Node: falta")
		w.expect("Pi " + pi.TestedVersion + ": está")
		w.answer(question, yesKeys)
		// their Pi has no search of the web: it is offered too
		w.answer("¿Instalo la búsqueda en la web?", "\r")
		w.expect("Uno")
		w.quit()
		w.installed(onlyNew...)
		if len(w.calls("npm")) != 0 {
			t.Error("npm ran")
		}
	})

	t.Run("an older Pi opens and is told", func(t *testing.T) {
		w := newShellWorld(t)
		root := filepath.Dir(filepath.Dir(filepath.Dir(os.Getenv("NXY_PI"))))
		mustWrite(t, filepath.Join(root, "package.json"), `{"version":"`+pi.MinVersion+`"}`)
		w.open()
		w.resize(150, 44) // the command is seen in one row
		w.showing(pi.MinVersion, pi.TestedVersion, "npm i -g")
		w.quit()
		if strings.Contains(w.s.Output(), question) {
			t.Errorf("it asked:\n%s", w.s.Output())
		}
	})

	t.Run("without a terminal it neither asks nor installs", func(t *testing.T) {
		w := newBareWorld(t)
		for lang, want := range map[string]string{"es": "no encontré Pi", "en": "Pi was not found"} {
			code, out, errs := runCmd(t, "hola\n", "shell", "--lang", lang)
			if code != 1 || out != "" || !strings.Contains(errs, "nxy shell --check") || !strings.Contains(errs, want) {
				t.Errorf("%s: exit %d, stdout %q, stderr %q", lang, code, out, errs)
			}
		}
		if _, err := os.Stat(w.tools); err == nil || w.asked.Load() != 0 {
			t.Errorf("it installed: %d downloads", w.asked.Load())
		}
	})

	t.Run("in English", func(t *testing.T) {
		w := newBareWorld(t)
		w.start("--lang", "en")
		w.expect("Node: missing")
		w.answer("Install?", "no\r")
		w.expect("by hand")
		w.ends(1)
	})

	t.Run("from zero to talking with Claude", func(t *testing.T) {
		w := newBareWorld(t)
		t.Setenv(fakeNoModelsVar, "1")
		w.start()
		w.answer(question, yesKeys)
		w.choose("Falta instalar", "claude", "\r")
		w.expect("¿Instalar lo que falta para Claude?") // the title of the window of both
		w.choose("pi-claude-bridge "+bridgeTested, "\x1b[A", "\r")
		w.expect("clave para claude-in")
		w.send(secretKey + "\r")
		w.expect("Entraste a Claude.")
		w.choose("Puenteado", "\r")
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()

		w.installed(append([]string{"claude-bridge/" + bridgeTested}, bothNew...)...)
		w.untouched()
		// there is no claude in PATH: the one run is the copy of the bridge
		if logins := w.signIns("claude"); len(logins) != 1 || !slices.Equal(logins[0].Args, []string{"auth", "login"}) {
			t.Errorf("logins: %+v", logins)
		}
	})

	t.Run("the fixes name the tested version", func(t *testing.T) {
		for _, lang := range []string{"es", "en"} {
			for _, key := range []string{"pi.fix.no_pi", "pi.fix.old_pi", "pi.fix.no_permissions", "pi.locate.hint"} {
				if got := words.New(lang).Say(key); !strings.Contains(got, "@"+pi.TestedVersion) {
					t.Errorf("%s %s: %q", lang, key, got)
				}
			}
		}
	})
}

func TestShellCheck(t *testing.T) {
	t.Run("offers what is missing and then finds it all", func(t *testing.T) {
		w := newBareWorld(t)
		w.start("--check")
		w.answer(question, yesKeys)
		w.expect("Proveedor: listo")
		w.ends(0)
		w.installed(bothNew...)
		w.untouched()

		code, out, errs := runCmd(t, "", "shell", "--check", "--lang", "es")
		for _, want := range []string{"Node " + kit.NodeVersion + ": está", "Pi " + pi.TestedVersion + ": está", "Proveedor: listo (falso, otro)"} {
			if code != 0 || !strings.Contains(out, want) {
				t.Errorf("exit %d, %q does not say %q: %q", code, out, want, errs)
			}
		}
		if strings.Contains(out, question) || strings.Contains(out, "Puente") || w.saved() != 0 {
			t.Errorf("%q, %d chats saved", out, w.saved())
		}

		t.Setenv(fakeBridgeVar, "1")
		code, out, errs = runCmd(t, "", "shell", "--check", "--lang", "en")
		if code != 0 || !strings.Contains(out, "Claude bridge: installed") {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}
		t.Setenv(fakeBridgeVar, "")
		t.Setenv(fakeNoModelsVar, "1")
		code, out, errs = runCmd(t, "", "shell", "--check", "--lang", "es")
		if code != 1 || !strings.Contains(out, "Proveedor: falta") || !strings.Contains(errs, "/login") {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}
	})

	t.Run("repairs a bridge left incomplete", func(t *testing.T) {
		w := newBareWorld(t)
		w.start("--check")
		w.answer(question, yesKeys)
		w.ends(0)
		// whole for npm, but without its claude
		folder := filepath.Join(w.tools, "claude-bridge", bridgeTested)
		mustWrite(t, filepath.Join(folder, "node_modules", "pi-claude-bridge", "package.json"), `{"version":"`+bridgeTested+`"}`)
		mustWrite(t, filepath.Join(folder, "node_modules", "pi-claude-bridge", "src", "index.ts"), "")

		w.start("--check")
		w.expect("Puente de Claude: incompleto")
		w.expect("pi-claude-bridge " + bridgeTested)
		w.answer(question, "\r")
		// the Pi is that of nxy, so it says how to get a pi first
		w.expect("npm i -g " + pi.Package + "@" + pi.TestedVersion)
		w.expect("pi install npm:pi-claude-bridge@" + bridgeTested)
		w.ends(1)

		w.start("--check")
		w.answer(question, yesKeys)
		w.expect("Puente de Claude: instalado")
		w.ends(0)
		code, out, errs := runCmd(t, "", "shell", "--check", "--lang", "es")
		if code != 0 || !strings.Contains(out, "Puente de Claude: instalado") || strings.Contains(out, question) {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}
	})

	t.Run("says it is all there only when nothing is missing nor old", func(t *testing.T) {
		const all, pending = "Está todo.", "La shell anda. Pendiente: "
		w := newBareWorld(t)
		t.Setenv(fakeNPMVar, "fail-web")
		w.start("--check")
		w.answer(question, yesKeys)
		w.expect(pending + "la búsqueda en la web")
		w.ends(0)
		if strings.Contains(w.s.Output(), all) {
			t.Errorf("says %q:\n%s", all, w.s.Output())
		}
		code, out, errs := runCmd(t, "", "shell", "--check", "--lang", "es")
		if code != 0 || !strings.Contains(out, pending) || strings.Contains(out, all) {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}

		t.Setenv(fakeNPMVar, "")
		w.start("--check")
		w.answer(question, yesKeys)
		w.expect(all)
		w.ends(0)

		old := newShellWorld(t)
		root := filepath.Dir(filepath.Dir(filepath.Dir(os.Getenv("NXY_PI"))))
		mustWrite(t, filepath.Join(root, "package.json"), `{"version":"`+pi.MinVersion+`"}`)
		old.start("--check")
		old.expect(pending)
		old.ends(0)
		if strings.Contains(old.s.Output(), all) {
			t.Errorf("says %q:\n%s", all, old.s.Output())
		}
	})

	t.Run("a no", func(t *testing.T) {
		w := newBareWorld(t)
		w.start("--check")
		w.answer(question, "\r")
		w.expect(byHandText)
		w.ends(1)
		w.installed()
	})

	t.Run("without a terminal", func(t *testing.T) {
		w := newBareWorld(t)
		code, out, errs := runCmd(t, "s\n", "shell", "--check", "--lang", "es")
		if code != 1 || !strings.Contains(out, "Node: falta") || !strings.Contains(out, "Pi: falta") || strings.Contains(out, question) || errs == "" {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}
		if w.asked.Load() != 0 {
			t.Error("it downloaded")
		}
	})
}

func TestShellWebInstall(t *testing.T) {
	const installed, missing = "Búsqueda en la web: instalada", "Búsqueda en la web: falta"
	const failed = "No se pudo instalar la búsqueda en la web"
	engine := []string{"node/" + kit.NodeVersion, "pi/" + pi.TestedVersion}
	check := func(t *testing.T, want string) {
		t.Helper()
		code, out, errs := runCmd(t, "", "shell", "--check", "--lang", "es")
		if code != 0 || !strings.Contains(out, want) || strings.Contains(out, question) {
			t.Errorf("exit %d, %q does not say %q: %q", code, out, want, errs)
		}
	}
	pkg := func(w *bareWorld, v string) string {
		return filepath.Join(w.tools, "web-access", v, "node_modules", "pi-web-access")
	}

	t.Run("with the engine and under the same yes", func(t *testing.T) {
		w := newBareWorld(t)
		w.start("--check")
		w.expect("pi-web-access " + webTested + ", unos")
		w.showing(question)
		if w.asked.Load() != 0 {
			t.Fatal("it downloaded before the answer")
		}
		w.answer(question, yesKeys)
		w.expect("Proveedor: listo")
		w.ends(0)
		w.installed(bothNew...)
		if _, err := os.Stat(filepath.Join(pkg(w, webTested), "LICENSE")); err != nil {
			t.Error(err)
		}
		w.untouched()
		check(t, installed)
	})

	t.Run("a failure leaves the engine and the shell opens", func(t *testing.T) {
		w := newBareWorld(t)
		t.Setenv(fakeNPMVar, "fail-web")
		w.start()
		w.answer(question, yesKeys)
		w.expect(failed)
		w.expect("Uno")
		w.quit()
		w.installed(engine...)
	})

	t.Run("--check offers it, and a no is not a failure", func(t *testing.T) {
		w := newBareWorld(t)
		t.Setenv(fakeNPMVar, "fail-web")
		w.start("--check")
		w.answer(question, yesKeys)
		w.expect(failed)
		// it was just tried: it does not ask again
		w.expect("Proveedor: listo")
		w.ends(0)
		check(t, missing)
		code, out, errs := runCmd(t, "", "shell", "--check", "--lang", "en")
		if code != 0 || !strings.Contains(out, "Web search: missing") {
			t.Errorf("exit %d, %q %q", code, out, errs)
		}

		t.Setenv(fakeNPMVar, "")
		w.start("--check")
		w.expect(missing)
		w.expect("pi-web-access " + webTested)
		w.answer(question, "\r")
		w.expect("pi install npm:pi-web-access@" + webTested)
		w.ends(0)
		w.installed(engine...)

		w.start("--check")
		w.answer(question, yesKeys)
		w.ends(0)
		w.installed(bothNew...)
		check(t, installed)
	})

	t.Run("an older or broken one is told and offered", func(t *testing.T) {
		w := newBareWorld(t)
		w.start("--check")
		w.answer(question, yesKeys)
		w.ends(0)

		if err := os.RemoveAll(filepath.Join(w.tools, "web-access")); err != nil {
			t.Fatal(err)
		}
		const older = "0.48.0"
		mustWrite(t, filepath.Join(pkg(w, older), "package.json"), `{"version":"`+older+`"}`)
		mustWrite(t, filepath.Join(pkg(w, older), "dist", "index.js"), "")
		check(t, "Búsqueda en la web: es vieja ("+older)
		w.start("--check")
		w.answer(question, yesKeys)
		w.ends(0)
		w.installed(bothNew...)

		if err := os.Remove(filepath.Join(pkg(w, webTested), "dist", "index.js")); err != nil {
			t.Fatal(err)
		}
		check(t, "Búsqueda en la web: incompleta")
		w.start("--check")
		w.answer(question, yesKeys)
		w.ends(0)
		check(t, installed)

		// there, whole and not loading: it is told and installed again
		entry := filepath.Join(pkg(w, webTested), "dist", "index.js")
		mustWrite(t, entry, "roto")
		check(t, "Búsqueda en la web: no carga (Cannot find module 'x')")
		w.start("--check")
		w.expect("no carga")
		w.answer(question, yesKeys)
		w.ends(0)
		if data, err := os.ReadFile(entry); err != nil || string(data) == "roto" {
			t.Errorf("not installed again: %q %v", data, err)
		}
		check(t, installed)
	})

	t.Run("the one of the person is used", func(t *testing.T) {
		w := newBareWorld(t)
		agent := t.TempDir()
		t.Setenv("PI_CODING_AGENT_DIR", agent)
		mustWrite(t, filepath.Join(agent, "settings.json"), `{"packages":["npm:pi-web-access"]}`)
		w.start("--check")
		w.answer(question, yesKeys)
		w.expect(installed)
		w.ends(0)
		w.installed(engine...)
		if strings.Contains(w.s.Output(), "pi-web-access "+webTested) {
			t.Errorf("it offered it:\n%s", w.s.Output())
		}
	})
}

// answer waits for a question and for its keys to be taken, and types keys.
func (w *shellWorld) answer(question, keys string) {
	w.t.Helper()
	w.showing(question) // on the screen, whatever was written before it
	// A question that has just shown up takes no key for a while, and each one
	// it drops starts that while again: keys sent on the clock of the test are
	// lost on a slow machine. That it takes them is seen: an arrow moves the
	// mark, and the other one puts it back where it came.
	w.takes()
	w.send(keys)
}

// marked are the lines of the screen with the mark of the chosen option.
func (w *shellWorld) marked() string {
	var out []string
	for _, line := range strings.Split(w.s.Shown(), "\n") {
		if strings.Contains(line, "› ") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// takes waits until the question on the screen takes keys, and leaves its mark
// as it was. It tries the two arrows: at an end of the list one does not move.
// After each it waits longer than a question stays deaf, so that the next one is
// not dropped.
func (w *shellWorld) takes() {
	w.t.Helper()
	const up, down = "\x1b[A", "\x1b[B"
	came := w.marked()
	moves := func(key string, wanted func(marked string) bool) bool {
		w.send(key)
		for end := time.Now().Add(700 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if wanted(w.marked()) {
				return true
			}
		}
		return false
	}
	moved := func(now string) bool { return now != came }
	for end := time.Now().Add(shellWait); time.Now().Before(end); {
		for _, way := range [][2]string{{up, down}, {down, up}} {
			if !moves(way[0], moved) {
				continue
			}
			for time.Now().Before(end) {
				if moves(way[1], func(now string) bool { return now == came }) {
					return
				}
			}
		}
	}
	w.t.Fatalf("the question takes no key:\n%s", w.s.Shown())
}

// fakeNodeVersion is node --version of a fake node: the file version beside it
// says it, or else it is the one nxy installs.
func fakeNodeVersion() int {
	fakeCalled("node", os.Args[1:])
	v := kit.NodeVersion
	if self, err := os.Executable(); err == nil {
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(self), "version")); err == nil {
			v = string(b)
		}
	}
	_, _ = io.WriteString(os.Stdout, "v"+v+"\n")
	return 0
}

// fakeNPM is npm install of Pi: fakeNPMVar makes it fail or wait.
func fakeNPM(args []string) int {
	fakeCalled("npm", args)
	switch os.Getenv(fakeNPMVar) {
	case "fail-web":
		if strings.HasPrefix(args[len(args)-1], "pi-web-access@") {
			fmt.Fprintln(os.Stderr, "E404 not there")
			return 1
		}
	case "fail":
		fmt.Fprintln(os.Stderr, "E404 not there")
		return 1
	case "wait":
		_ = os.WriteFile(fakeStore(fakeNPMMark), nil, 0o600)
		time.Sleep(time.Minute)
		return 1
	}
	var prefix string
	for i, a := range args {
		if a == "--prefix" && i+1 < len(args) {
			prefix = args[i+1]
		}
	}
	if v, ok := strings.CutPrefix(args[len(args)-1], "pi-claude-bridge@"); ok {
		if plantedBridge(prefix, v) != nil {
			return 1
		}
		return 0
	}
	if v, ok := strings.CutPrefix(args[len(args)-1], "pi-web-access@"); ok {
		root := filepath.Join(prefix, "node_modules", "pi-web-access")
		for name, content := range map[string]string{
			"package.json":  `{"name":"pi-web-access","version":"` + v + `"}`,
			"dist/index.js": "export default () => {}\n",
			"LICENSE":       "MIT License\n",
		} {
			path := filepath.Join(root, filepath.FromSlash(name))
			if os.MkdirAll(filepath.Dir(path), 0o755) != nil || os.WriteFile(path, []byte(content), 0o644) != nil {
				return 1
			}
		}
		return 0
	}
	_, v, _ := strings.Cut(strings.TrimPrefix(args[len(args)-1], "@"), "@")
	root := filepath.Join(prefix, "node_modules", filepath.FromSlash(pi.Package))
	for name, content := range map[string]string{
		"package.json":       `{"version":"` + v + `","engines":{"node":">=22.19.0"}}`,
		"dist/bundle/cli.js": "",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(path), 0o755) != nil || os.WriteFile(path, []byte(content), 0o644) != nil {
			return 1
		}
	}
	return 0
}

// plantedBridge is what npm leaves of the bridge in prefix: its package and the
// copy of claude it brings, which is this binary.
func plantedBridge(prefix, v string) error {
	system, arch, name := runtime.GOOS, runtime.GOARCH, "claude"
	if system == "windows" {
		system, name = "win32", "claude.exe"
	}
	if arch == "amd64" {
		arch = "x64"
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	program, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	modules := filepath.Join(prefix, "node_modules")
	for path, content := range map[string][]byte{
		"pi-claude-bridge/package.json":                                      []byte(`{"name":"pi-claude-bridge","version":"` + v + `"}`),
		"pi-claude-bridge/src/index.ts":                                      []byte("export default () => {}\n"),
		"@anthropic-ai/claude-agent-sdk-" + system + "-" + arch + "/" + name: program,
	} {
		file := filepath.Join(modules, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, content, 0o755); err != nil {
			return err
		}
	}
	return nil
}
