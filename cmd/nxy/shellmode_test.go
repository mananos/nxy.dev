package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestShellOpensInMode: a chat is opened in the mode of --mode; without it, in
// the one the person saved, and only in a folder they trust; and else in Manual.
func TestShellOpensInMode(t *testing.T) {
	// saved is shell.mode in the config of the user.
	saved := func(t *testing.T, w *shellWorld, mode string) {
		t.Helper()
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"mode":"`+mode+`"}}`)
	}
	ofRepo := filepath.Join(".nxy", "config.json")

	// without a terminal, a command runs only if nothing is asked
	for _, c := range []struct {
		name  string
		set   func(*testing.T, *shellWorld)
		args  []string
		runs  bool
		lacks bool // nobody trusts the folder
	}{
		{name: "nothing saved is Manual"},
		{name: "--mode yolo", args: []string{"--mode", "yolo"}, runs: true},
		{name: "--mode=Yolo", args: []string{"--mode=Yolo"}, runs: true},
		{name: "the saved one", set: func(t *testing.T, w *shellWorld) { saved(t, w, "yolo") }, runs: true},
		{name: "--mode wins over the saved one", set: func(t *testing.T, w *shellWorld) { saved(t, w, "yolo") },
			args: []string{"--mode", "manual"}},
		{name: "a saved one that is none is Manual", set: func(t *testing.T, w *shellWorld) { saved(t, w, "turbo") }},
		{name: "the repo does not choose it", set: func(t *testing.T, w *shellWorld) {
			mustWrite(t, ofRepo, `{"shell":{"mode":"yolo"}}`)
		}},
		{name: "the repo does not change the saved one", set: func(t *testing.T, w *shellWorld) {
			saved(t, w, "yolo")
			mustWrite(t, ofRepo, `{"shell":{"mode":"manual"}}`)
		}, runs: true},
		{name: "a folder without trust is Manual", set: func(t *testing.T, w *shellWorld) {
			saved(t, w, "yolo")
			w.undecided()
		}, lacks: true},
		{name: "--mode holds there, as the person wrote it", set: func(t *testing.T, w *shellWorld) { w.undecided() },
			args: []string{"--mode", "yolo"}, runs: true, lacks: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newShellWorld(t)
			if c.set != nil {
				c.set(t, w)
			}
			code, out, errs := w.plain("corre:uno\n", c.args...)
			want := "fin1:no:" + denied
			if c.runs {
				want = "fin1:si"
			}
			if code != 0 || !strings.HasPrefix(out, want) {
				t.Fatalf("exit %d, stdout %q, stderr %q; want %q", code, out, errs, want)
			}
			if c.lacks {
				w.told() // without a terminal it does not ask, nor tell Pi
			}
		})
	}

	t.Run("a mode that is none, and --no-ask", func(t *testing.T) {
		w := newShellWorld(t)
		for _, c := range []struct {
			args []string
			want []string
		}{
			{[]string{"--mode", "turbo"}, []string{"turbo", "manual", "dynamic", "yolo"}},
			{[]string{"--mode="}, []string{"manual", "dynamic", "yolo"}},
			{[]string{"--mode"}, []string{"--mode", "valor"}},
			{[]string{"--no-ask"}, []string{"--no-ask", "--mode yolo"}},
			{[]string{"--no-ask=false"}, []string{"--mode yolo"}},
		} {
			code, out, errs := w.plain("hola\n", c.args...)
			if code != 1 || out != "" {
				t.Errorf("%q: exit %d, stdout %q", c.args, code, out)
			}
			for _, want := range c.want {
				if !strings.Contains(errs, want) {
					t.Errorf("%q: %q does not say %q", c.args, errs, want)
				}
			}
		}
		if _, err := os.Stat(w.lock); err == nil {
			t.Error("Pi was launched")
		}
		for _, lang := range []string{"es", "en"} {
			_, help, _ := runCmd(t, "", "shell", "--help", "--lang", lang)
			if !strings.Contains(help, "--mode manual|dynamic|auto|yolo") || strings.Contains(help, "--no-ask") {
				t.Errorf("%s: %q", lang, help)
			}
		}
	})

	t.Run("nxy config set does not take it", func(t *testing.T) {
		w := newShellWorld(t)
		for _, args := range [][]string{{"shell.mode", "yolo"}, {"shell.mode", "yolo", "--repo"}} {
			code, out, errs := runCmd(t, "", append([]string{"config", "set"}, args...)...)
			if code == 0 {
				t.Errorf("%q: %q %q", args, out, errs)
			}
		}
		for _, path := range []string{filepath.Join(w.home, "config.json"), ofRepo} {
			if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), "mode") {
				t.Errorf("%s: %s", path, b)
			}
		}
	})

	// absent is what is seen once the chat is up, which says no mode.
	manual := func(w *shellWorld) {
		w.t.Helper()
		for _, mode := range []string{"modo Yolo", "modo Dinámico"} {
			if strings.Contains(w.s.Shown(), mode) {
				w.t.Fatalf("%q is on the screen:\n%s", mode, w.s.Shown())
			}
		}
	}

	t.Run("the screen says the saved one", func(t *testing.T) {
		w := newShellWorld(t)
		saved(t, w, "dynamic")
		w.open()
		w.showing("modo Dinámico")
		w.quit()
	})

	t.Run("not the saved one where the person says not now", func(t *testing.T) {
		w := newShellWorld(t)
		saved(t, w, "yolo")
		w.undecided()
		w.start()
		w.showing("¿Confiás en esta carpeta?", "Esc ahora no")
		time.Sleep(700 * time.Millisecond)
		w.send("\r")
		w.expect("Uno")
		manual(w)
		w.quit()
	})

	t.Run("another chat chooses it again", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
		w.open()
		w.send("primera\r")
		w.expect("eco:primera")
		w.quit()

		w.open()
		manual(w)
		saved(t, w, "yolo") // as Ctrl+S, here or in another shell
		w.send("/sessions primera\r")
		w.expect("Elegí")
		time.Sleep(time.Second)
		w.send("\r")
		w.showing("eco:primera", "modo Yolo")
		w.quit()
	})
}

// TestShellAuto: Auto is chosen with --mode or saved by the person, never by a
// repo; it says that it asks the model more, and runs only what the review
// approves.
func TestShellAuto(t *testing.T) {
	const cost = "pedido de más al modelo"
	saved := func(t *testing.T, w *shellWorld) {
		t.Helper()
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"mode":"auto"}}`)
	}
	ofRepo := filepath.Join(".nxy", "config.json")

	for _, c := range []struct {
		name   string
		set    func(*testing.T, *shellWorld)
		args   []string
		runs   bool
		notice bool
	}{
		{name: "--mode auto", args: []string{"--mode", "auto"}, runs: true, notice: true},
		{name: "--mode=Auto", args: []string{"--mode=Auto"}, runs: true, notice: true},
		{name: "the saved one", set: saved, runs: true},
		{name: "the repo does not choose it", set: func(t *testing.T, w *shellWorld) {
			mustWrite(t, ofRepo, `{"shell":{"mode":"auto"}}`)
		}},
		{name: "a folder without trust is Manual", set: func(t *testing.T, w *shellWorld) {
			saved(t, w)
			w.undecided()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newShellWorld(t)
			if c.set != nil {
				c.set(t, w)
			}
			code, out, errs := w.plain("corre:uno\n", c.args...)
			want := "fin1:no:" + denied
			if c.runs {
				want = "fin1:si"
			}
			if code != 0 || !strings.HasPrefix(out, want) {
				t.Fatalf("exit %d, stdout %q, stderr %q; want %q", code, out, errs, want)
			}
			if got := strings.Contains(errs, cost); got != c.notice {
				t.Errorf("notice %v: %q", got, errs)
			}
		})
	}

	t.Run("without a terminal what is not approved is blocked, saying why", func(t *testing.T) {
		w := newShellWorld(t)
		code, out, errs := w.plain("corre:no\n", "--mode", "auto")
		if code != 0 || !strings.HasPrefix(out, "fin1:no:"+denied) {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
		}
		if !strings.Contains(errs, "no lo pediste") || strings.Contains(strings.ToLower(errs), "yolo") {
			t.Errorf("stderr %q", errs)
		}
	})

	t.Run("the help names it", func(t *testing.T) {
		newShellWorld(t)
		for _, lang := range []string{"es", "en"} {
			_, help, _ := runCmd(t, "", "shell", "--help", "--lang", lang)
			if !strings.Contains(help, "--mode manual|dynamic|auto|yolo") {
				t.Errorf("%s: %q", lang, help)
			}
		}
	})

	t.Run("nxy config show says it and set does not take it", func(t *testing.T) {
		w := newShellWorld(t)
		line := func() string {
			code, out, errs := runCmd(t, "", "config", "show")
			if code != 0 {
				t.Fatalf("exit %d: %q %q", code, out, errs)
			}
			for _, l := range strings.Split(out, "\n") {
				if strings.Contains(l, "shell.mode") {
					return l
				}
			}
			t.Fatalf("no shell.mode:\n%s", out)
			return ""
		}
		mustWrite(t, ofRepo, `{"shell":{"mode":"auto"}}`)
		if got := line(); !strings.Contains(got, "manual") || !strings.Contains(got, "predeterminado") || !strings.Contains(got, "/mode") {
			t.Errorf("unsaved: %q", got)
		}
		saved(t, w)
		if got := line(); !strings.Contains(got, "auto") || !strings.Contains(got, "usuario") || !strings.Contains(got, "/mode") {
			t.Errorf("saved: %q", got)
		}
		code, out, errs := runCmd(t, "", "config", "set", "shell.mode", "auto")
		if code == 0 || !strings.Contains(out+errs, "/mode") {
			t.Errorf("set: exit %d, %q %q", code, out, errs)
		}
	})

	t.Run("on the screen what is reviewed says it, and what is asked says why", func(t *testing.T) {
		w := newShellWorld(t)
		w.open("--mode", "auto")
		w.showing("modo Auto", cost)
		w.send("corre:uno\r")
		w.showing("fin1:si", "revisado")
		w.send("corre:no\r")
		w.answer("Revisión: no lo pediste.", "\r")
		w.showing("fin2:si")
		w.quit()
	})
}
