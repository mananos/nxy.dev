package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/ptytest"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// github is a fake GitHub: the list of releases, their binary and checksums,
// and what was asked of it.
type github struct {
	server *httptest.Server
	asked  []string
}

// published is one release of the fake; bad gives it a wrong checksum.
type published struct {
	v, notes string
	bad      bool
}

func fakeGitHub(t *testing.T, program string, releases ...published) *github {
	t.Helper()
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	g := &github{}
	g.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.asked = append(g.asked, r.URL.Path)
		var listed []map[string]any
		for _, p := range releases {
			asset := "nxy_" + p.v + "_" + runtime.GOOS + "_" + runtime.GOARCH
			if runtime.GOOS == "windows" {
				asset += ".exe"
			}
			switch r.URL.Path {
			case "/" + p.v + "/bin":
				w.Write(content)
				return
			case "/" + p.v + "/sums":
				sum := sha256.Sum256(content)
				if p.bad {
					sum = sha256.Sum256(nil)
				}
				fmt.Fprintf(w, "%x  %s\n", sum, asset)
				return
			}
			listed = append(listed, map[string]any{
				"tag_name": "v" + p.v, "html_url": "https://example.test/" + p.v, "body": p.notes,
				"assets": []map[string]string{
					{"name": asset, "browser_download_url": g.server.URL + "/" + p.v + "/bin"},
					{"name": "checksums.txt", "browser_download_url": g.server.URL + "/" + p.v + "/sums"},
				},
			})
		}
		_ = json.NewEncoder(w).Encode(listed)
	}))
	t.Cleanup(g.server.Close)
	return g
}

// TestShellUpdate is /update in an installed shell: it downloads, and the new
// version is the one that opens next; --back returns to the one before.
func TestShellUpdate(t *testing.T) {
	stable, next := buildNxy(t, "3.0.0"), buildNxy(t, "3.1.0-beta.1")
	es := words.New("es")
	w := newShellWorld(t)
	installShell(t, w.home, stable, "3.0.0")
	dir := filepath.Join(w.home, "shell")
	if _, err := update.Choose(dir, "beta", ""); err != nil {
		t.Fatal(err)
	}
	g := fakeGitHub(t, next, published{v: "3.1.0-beta.1", notes: "Charlas más rápidas."})
	t.Setenv("NXY_UPDATE_URL", g.server.URL)

	// open types nxy shell, through the launcher of the shell.
	open := func() {
		t.Helper()
		argv := []string{filepath.Join(dir, "bin", "nxy")}
		if runtime.GOOS == "windows" {
			argv = []string{"cmd.exe", "/d", "/c", filepath.Join(dir, "bin", "nxy.cmd")}
		}
		s, err := ptytest.Start(append(argv, "shell", "--lang", "es"), []string{shellTestVar + "=1"}, 120, 30)
		if errors.Is(err, ptytest.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		w.s = s
		w.expect("falso")
	}
	trial := es.Say("shell.trial", "version", "3.1.0-beta.1")

	open()
	w.send("/update\r")
	w.showing("Charlas más rápidas.", es.Say("shell.update.yes"))
	w.send("\x1b[A")
	w.send("\r")
	w.showing("Listo: la 3.1.0-beta.1")
	if strings.Contains(w.s.Shown(), trial) {
		t.Errorf("the new one is used before opening again:\n%s", w.s.Shown())
	}
	w.quit()

	open()
	w.showing(trial)
	w.quit()

	r := runProgram(t, w.home, map[string]string{"NXY_HOME": w.home}, "",
		filepath.Join(dir, "3.1.0-beta.1", exeName("nxy")), "update", "--lang", "es", "--back")
	if r.code != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", r.code, r.stdout, r.stderr)
	}
	open()
	if strings.Contains(w.s.Shown(), trial) {
		t.Errorf("--back did not return:\n%s", w.s.Shown())
	}
	w.quit()
}

func TestUpdate(t *testing.T) {
	nxy := buildNxy(t, "3.0.0")
	fake := buildInstalled(t)
	es, en := words.New("es"), words.New("en")

	// shellOn is an installed shell, without the plugin; the first version is in use.
	shellOn := func(t *testing.T, channel string, versions ...string) string {
		t.Helper()
		user := userFolder(t)
		installShell(t, user, nxy, versions...)
		if _, err := update.Choose(filepath.Join(user, "shell"), channel, ""); err != nil {
			t.Fatal(err)
		}
		return user
	}
	run := func(t *testing.T, user string, g *github, lang, stdin string, args ...string) result {
		t.Helper()
		dir := filepath.Join(user, "shell")
		s, err := update.ReadState(dir)
		if err != nil {
			t.Fatal(err)
		}
		argv := append([]string{filepath.Join(dir, s.Current, exeName("nxy")), "update", "--lang", lang}, args...)
		return runProgram(t, user, map[string]string{"NXY_HOME": user, "NXY_UPDATE_URL": g.server.URL}, stdin, argv...)
	}
	state := func(t *testing.T, user, channel, current, previous string) {
		t.Helper()
		s, err := update.ReadState(filepath.Join(user, "shell"))
		if err != nil {
			t.Fatal(err)
		}
		if s.Channel != channel || s.Current != current || s.Previous != previous {
			t.Errorf("state: channel=%q current=%q previous=%q, want %q %q %q", s.Channel, s.Current, s.Previous, channel, current, previous)
		}
	}
	says := func(t *testing.T, r result, code int, texts ...string) {
		t.Helper()
		if r.code != code {
			t.Errorf("code=%d, want %d; stdout=%q stderr=%q", r.code, code, r.stdout, r.stderr)
		}
		for _, text := range texts {
			if !strings.Contains(r.stdout+r.stderr, text) {
				t.Errorf("does not say %q: stdout=%q stderr=%q", text, r.stdout, r.stderr)
			}
		}
	}

	t.Run("yes", func(t *testing.T) {
		for _, c := range []struct {
			lang, answer string
			said         *words.Words
		}{{"es", "s\n", es}, {"es", "Sí\r\n", es}, {"en", "y\n", en}, {"en", "yes", en}} {
			user := shellOn(t, "", "3.0.0")
			g := fakeGitHub(t, fake, published{v: "3.0.0"}, published{v: "3.1.0", notes: "Charlas \x1b[31mmás\x1b[0m rápidas\x1b]0;x\a."}, published{v: "3.2.0-beta.1"})
			r := run(t, user, g, c.lang, c.answer)
			says(t, r, 0,
				c.said.Say("update.current", "version", "3.0.0", "channel", "stable"),
				c.said.Say("update.offer", "version", "3.1.0"),
				"Charlas más rápidas.",
				c.said.Say("update.question"),
				c.said.Say("update.done", "version", "3.1.0"))
			if strings.ContainsAny(r.stdout, "\x1b\a") || strings.Contains(r.stdout, "[31m") || strings.Contains(r.stdout, "3.2.0") {
				t.Errorf("%q: stdout=%q", c.answer, r.stdout)
			}
			state(t, user, "", "3.1.0", "3.0.0")
		}
	})

	t.Run("no", func(t *testing.T) {
		for _, answer := range []string{"", "\n", "n\n", "no\n", "si no\n"} {
			user := shellOn(t, "", "3.0.0")
			g := fakeGitHub(t, fake, published{v: "3.1.0-beta.1"})
			was := tree(t, filepath.Join(user, "shell"))
			r := run(t, user, g, "es", answer, "--channel", "beta")
			says(t, r, 0, es.Say("update.question"), es.Say("update.declined"))
			if got := tree(t, filepath.Join(user, "shell")); got != was {
				t.Errorf("%q changed the shell:\n%s\nwas\n%s", answer, got, was)
			}
			if len(g.asked) != 1 {
				t.Errorf("%q downloaded: %v", answer, g.asked)
			}
		}
	})

	t.Run("up to date", func(t *testing.T) {
		user := shellOn(t, "", "3.0.0")
		g := fakeGitHub(t, fake, published{v: "3.0.0"}, published{v: "2.9.0"})
		says(t, run(t, user, g, "es", ""), 0, es.Say("update.current", "version", "3.0.0", "channel", "stable"), es.Say("update.latest"))
		state(t, user, "", "3.0.0", "")
		says(t, run(t, user, g, "en", "", "--channel=beta"), 0, en.Say("update.latest"))
		state(t, user, "beta", "3.0.0", "")
		if len(g.asked) != 2 {
			t.Errorf("asked %v", g.asked)
		}
	})

	t.Run("beta and back to stable", func(t *testing.T) {
		g := fakeGitHub(t, fake, published{v: "3.0.0"}, published{v: "3.1.0-beta.1"})
		user := shellOn(t, "", "3.0.0")
		says(t, run(t, user, g, "es", "s\n"), 0, es.Say("update.latest"))
		says(t, run(t, user, g, "es", "s\n", "--channel", "beta"), 0, es.Say("update.done", "version", "3.1.0-beta.1"))
		state(t, user, "beta", "3.1.0-beta.1", "3.0.0")

		user = shellOn(t, "beta", "3.1.0-beta.1")
		says(t, run(t, user, g, "es", "s\n", "--channel", "stable"), 0,
			es.Say("update.offer", "version", "3.0.0"), "https://example.test/3.0.0", es.Say("update.done", "version", "3.0.0"))
		state(t, user, "stable", "3.0.0", "3.1.0-beta.1")
	})

	t.Run("no stable yet", func(t *testing.T) {
		g := fakeGitHub(t, fake, published{v: "2.9.0"}, published{v: "3.1.0-beta.1"})
		user := shellOn(t, "beta", "3.1.0-beta.1")
		r := run(t, user, g, "es", "s\n", "--channel", "stable")
		says(t, r, 0, es.Say("update.no_stable", "version", "3.1.0-beta.1"))
		if strings.Contains(r.stdout, es.Say("update.question")) {
			t.Errorf("offers 2.9.0: %q", r.stdout)
		}
		state(t, user, "stable", "3.1.0-beta.1", "")
	})

	t.Run("without notes", func(t *testing.T) {
		for lang, said := range map[string]*words.Words{"es": es, "en": en} {
			g := fakeGitHub(t, fake, published{v: "3.1.0"})
			says(t, run(t, shellOn(t, "", "3.0.0"), g, lang, "\n"), 0, said.Say("update.note.link", "version", "3.1.0", "link", "https://example.test/3.1.0"))
		}
	})

	t.Run("failures", func(t *testing.T) {
		user := shellOn(t, "", "3.0.0")
		was := tree(t, filepath.Join(user, "shell"))
		unchanged := func() {
			t.Helper()
			if got := tree(t, filepath.Join(user, "shell")); got != was {
				t.Errorf("the shell changed:\n%s\nwas\n%s", got, was)
			}
		}
		wrong := fakeGitHub(t, fake, published{v: "3.1.0", bad: true})
		says(t, run(t, user, wrong, "es", "s\n", "--channel", "beta"), 1, "nxy update: "+es.Say("update.sum"))
		unchanged()
		gone := fakeGitHub(t, fake)
		gone.server.Close()
		says(t, run(t, user, gone, "en", "s\n", "--channel", "beta"), 1, strings.TrimSuffix(en.Say("update.offline"), "{cause}"))
		unchanged()
		says(t, run(t, user, gone, "es", "", "--back"), 1, es.Say("update.back"))
		unchanged()
		says(t, run(t, user, gone, "es", "", "--channel", "nightly"), 1, es.Say("update.bad_channel", "channel", "nightly"), es.Say("update.usage"))
		says(t, run(t, user, gone, "es", "", "--yes"), 1, es.Say("update.unknown", "option", "--yes"), es.Say("update.usage"))
		says(t, run(t, user, gone, "es", "", "--back", "--channel", "beta"), 1, es.Say("update.usage"))
		says(t, run(t, user, gone, "es", "", "--channel"), 1, es.Say("update.missing_value", "option", "--channel"))
		says(t, run(t, user, gone, "en", "", "--help"), 0, en.Say("update.usage"))
		unchanged()
	})

	t.Run("back", func(t *testing.T) {
		g := fakeGitHub(t, fake)
		g.server.Close()
		for _, c := range consoles(t) {
			user := shellOn(t, "beta", "3.1.0", "3.0.0")
			if err := os.WriteFile(filepath.Join(user, "shell", "3.1.0", exeName("nxy")), []byte("broken\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			r := c.run(t, user, "", map[string]string{"NXY_UPDATE_URL": g.server.URL}, "update", "--lang", "es", "--back")
			says(t, r, 0, es.Say("update.returned", "version", "3.0.0"))
			state(t, user, "beta", "3.0.0", "3.1.0")
		}
	})

	// The version in use does not start, so the launcher runs the previous one,
	// and update replaces it even if it is the latest.
	t.Run("repair", func(t *testing.T) {
		g := fakeGitHub(t, fake, published{v: "3.1.0"})
		user := shellOn(t, "", "3.1.0", "3.0.0")
		broken := filepath.Join(user, "shell", "3.1.0", exeName("nxy"))
		if err := os.WriteFile(broken, []byte("broken\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		c := consoles(t)[0]
		r := c.run(t, user, "s\n", map[string]string{"NXY_UPDATE_URL": g.server.URL}, "update", "--lang", "es")
		says(t, r, 0, es.Say("update.current", "version", "3.0.0", "channel", "stable"), es.Say("update.done", "version", "3.1.0"))
		state(t, user, "", "3.1.0", "3.0.0")
	})

	t.Run("not the shell", func(t *testing.T) {
		g := fakeGitHub(t, fake, published{v: "3.1.0"})
		user := userFolder(t)
		for _, program := range []string{filepath.Join(user, "bin", "3.0.0", exeName("nxy")), filepath.Join(user, "dev", exeName("nxy"))} {
			copyFile(t, nxy, program)
			r := runProgram(t, user, map[string]string{"NXY_HOME": user, "NXY_UPDATE_URL": g.server.URL}, "s\n", program, "update", "--lang", "es")
			says(t, r, 1, es.Say("update.install"), "/main/install/nxy.")
		}
		if len(g.asked) != 0 {
			t.Errorf("asked %v", g.asked)
		}
		if _, err := os.Stat(filepath.Join(user, "shell")); err == nil {
			t.Error("made a shell")
		}
	})
}
