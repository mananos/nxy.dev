package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShellLang(t *testing.T) {
	t.Run("the first one set decides", func(t *testing.T) {
		cases := []struct {
			name, asked, user, repo, system, want string
		}{
			{name: "nothing", want: "en"},
			{name: "the system", system: "es_AR.UTF-8", want: "es"},
			{name: "a system in neither", system: "fr-FR", want: "en"},
			{name: "the user's config over the system", user: "es", system: "en-US", want: "es"},
			{name: "the folder's config over the user's", user: "es", repo: "en", system: "es-ES", want: "en"},
			{name: "--lang over all", asked: "es", user: "en", repo: "en", system: "en-US", want: "es"},
			{name: "--lang in neither", asked: "fr", user: "es", system: "es-ES", want: "en"},
			{name: "the config in neither", user: "pt", system: "es-ES", want: "en"},
		}
		for _, c := range cases {
			home, dir := t.TempDir(), t.TempDir()
			t.Setenv("NXY_HOME", home)
			if c.user != "" {
				mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"lang":"`+c.user+`"}}`)
			}
			if c.repo != "" {
				mustWrite(t, filepath.Join(dir, ".nxy", "config.json"), `{"shell":{"lang":"`+c.repo+`"}}`)
			}
			if got := shellLang(c.asked, dir, func() string { return c.system }); got != c.want {
				t.Errorf("%s: %q, want %q", c.name, got, c.want)
			}
		}
	})

	t.Run("what is wrong when opening is said in the language", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("NXY_HOME", home)
		t.Chdir(t.TempDir())
		mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"lang":"es"}}`)
		cases := []struct {
			args []string
			want []string
		}{
			{nil, []string{"no llegó ningún mensaje"}},
			{[]string{"--lang", "en"}, []string{"no message came in"}},
			{[]string{"--lang=fr"}, []string{"no message came in"}},
			{[]string{"--nope", "--lang", "en"}, []string{"--nope is not an option", "usage: nxy shell"}},
			{[]string{"--help", "--nope", "--lang", "en"}, []string{"--nope is not an option"}},
			{[]string{"--nope"}, []string{"--nope no es una opción"}},
			{[]string{"--lang", "en", "--effort"}, []string{"--effort needs a value"}},
			{[]string{"--model"}, []string{"a --model le falta el valor"}},
			{[]string{"--lang", "en", "--no-ask=maybe"}, []string{`"maybe" is not a valid value for --no-ask`}},
			{[]string{"--lang", "en", "extra"}, []string{"usage: nxy shell"}},
			{[]string{"--lang", "en", "--continue", "--resume"}, []string{"usage: nxy shell"}},
		}
		for _, c := range cases {
			code, out, errb := runCmd(t, "", append([]string{"shell"}, c.args...)...)
			if code != 1 || out != "" {
				t.Errorf("%q: exit %d, stdout %q", c.args, code, out)
			}
			for _, want := range c.want {
				if !strings.Contains(errb, want) {
					t.Errorf("%q: %q does not say %q", c.args, errb, want)
				}
			}
			for _, raw := range []string{"flag ", "terminal.", "shell.open"} {
				if strings.Contains(errb, raw) {
					t.Errorf("%q: %q", c.args, errb)
				}
			}
		}
	})

	t.Run("the help is not a failure", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("NXY_HOME", home)
		t.Chdir(t.TempDir())
		mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"lang":"es"}}`)
		for _, c := range []struct {
			args []string
			want []string
		}{
			{[]string{"-h"}, []string{"uso: nxy shell", "--lang es|en", "Opciones"}},
			{[]string{"--help"}, []string{"uso: nxy shell", "--lang es|en", "Opciones"}},
			{[]string{"--help", "--lang", "en"}, []string{"usage: nxy shell", "--lang es|en", "Options"}},
			{[]string{"-h", "--lang=en"}, []string{"usage: nxy shell", "--lang es|en", "Options"}},
		} {
			code, out, errb := runCmd(t, "", append([]string{"shell"}, c.args...)...)
			if code != 0 || errb != "" {
				t.Errorf("%q: exit %d, stderr %q", c.args, code, errb)
			}
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("%q: %q does not say %q", c.args, out, want)
				}
			}
			if strings.Contains(out, "shell.open") {
				t.Errorf("%q: %q", c.args, out)
			}
		}
	})

	for _, l := range []struct {
		lang, onlyThis, keys, leave, resume, nothing, noChat string
	}{
		{"es", "siempre este comando", "Escribir", "otra vez para salir", "Para retomar esta charla",
			"no hay charlas guardadas", "no hay ninguna charla nada"},
		{"en", "always this command", "Typing", "again to exit", "To resume this chat",
			"there are no saved chats", "there is no chat nada"},
	} {
		t.Run("a whole chat in "+l.lang, func(t *testing.T) {
			w := newShellWorld(t)
			mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
			for _, c := range []struct {
				args []string
				want string
			}{{[]string{"--continue"}, l.nothing}, {[]string{"--resume", "nada"}, l.noChat}} {
				w.start(append([]string{"--lang", l.lang}, c.args...)...)
				w.expect(c.want)
				if code, err := w.s.Wait(shellWait); err != nil || code != 1 {
					t.Fatalf("exit %d, %v\n%s", code, err, w.s.Output())
				}
			}

			w.open("--lang", l.lang)
			w.resize(150, 80) // the whole of the help is to be seen
			w.send("hola\r")
			w.expect("eco:hola")
			w.send("corre:uno\r")
			w.expect(l.onlyThis)
			time.Sleep(time.Second)
			w.send("\r")
			w.expect("fin1:si")
			w.send("/help\r")
			// whole, from its title to its last line
			w.showing(l.keys, "Ctrl+Q", "Ctrl+R", "Ctrl+O", "Ctrl+T", "Ctrl+F", "/compact", "--lang es|en", "--continue")
			time.Sleep(time.Second)
			w.send("\x1b")
			time.Sleep(time.Second)
			w.quitSaying(l.leave)
			w.howToResume()
			if !strings.Contains(w.s.Output(), l.resume) {
				t.Fatalf("it does not say %q:\n%s", l.resume, w.s.Output())
			}
		})
	}

	t.Run("a chat saved in Spanish opens in English", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, installedPiSession(), "")
		w.open("--lang", "es")
		w.send("corre:uno\r")
		w.expect("siempre este comando")
		time.Sleep(time.Second)
		w.send("\x1b[B\x1b[B\x1b[B\r")
		w.expect("contestar")
		w.send("peligroso\r")
		w.expect("fin1:no:" + denied + "peligroso")
		w.quitSaying("otra vez")
		id := w.howToResume()

		w.start("--lang", "en", "--resume", id)
		w.expect("fin1:no:" + denied + "peligroso")
		w.send("sigue\r")
		w.expect("eco:sigue")
		w.quitSaying("again to exit")
		if got := w.howToResume(); got != id {
			t.Fatalf("resume %s, want %s", got, id)
		}
		if n := w.saved(); n != 1 {
			t.Fatalf("%d sessions saved", n)
		}
	})

	// what each language shows of the notice of the bridge, on one line
	bridge := map[string]string{"es": "este puente es sólo para uso propio", "en": "this bridge is only for your own use"}
	for first, then := range map[string]string{"en": "es", "es": "en"} {
		leave := map[string]string{"es": "otra vez", "en": "again to exit"}
		t.Run("a chat on the bridge in "+first+" does not tell its notice, nor resumed in "+then, func(t *testing.T) {
			w := newShellWorld(t)
			t.Setenv(fakeBridgeVar, "1")
			mustWrite(t, installedPiSession(), "")
			w.open("--lang", first)
			w.send("hola\r")
			w.expect("eco:hola")
			w.quitSaying(leave[first])
			id := w.howToResume()
			said := w.s.Output()

			w.start("--lang", then, "--resume", id)
			w.expect("eco:hola")
			w.send("sigue\r")
			w.expect("eco:sigue")
			w.quitSaying(leave[then])

			files, err := filepath.Glob(filepath.Join(w.home, "sessions", "*", id+".jsonl"))
			if err != nil || len(files) != 1 {
				t.Fatalf("%q, %v", files, err)
			}
			saved, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			for where, got := range map[string]string{"saved": string(saved), "new": said, "resumed": w.s.Output()} {
				for _, text := range bridge {
					if strings.Contains(got, text) {
						t.Errorf("%s: the chat tells it:\n%s", where, got)
					}
				}
			}
		})
	}

	// what of it fits in one row of the question
	for lang, notice := range map[string]string{"es": "este puente es sólo para uso", "en": "this bridge is only for your"} {
		t.Run("installing the bridge tells its notice in "+lang, func(t *testing.T) {
			w := newShellWorld(t)
			// new chats start on Claude, without the bridge
			mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"model":"claude-bridge/opus"}}`)
			w.start("--check", "--lang", lang)
			w.showing(notice)
			time.Sleep(700 * time.Millisecond)
			w.send("\r") // a no: nothing is installed
			w.ends(1)
		})
	}

	t.Run("the catalog is not read when the program starts", func(t *testing.T) {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(self, "version")
		cmd.Env = append(os.Environ(), shellTestVar+"=1", "GODEBUG=inittrace=1")
		var errb bytes.Buffer
		cmd.Stderr = &errb
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v: %s", err, errb.String())
		}
		if !strings.Contains(errb.String(), "init ") {
			t.Fatalf("no trace: %q", errb.String())
		}
		if strings.Contains(errb.String(), "internal/words ") {
			t.Errorf("words initializes:\n%s", errb.String())
		}
	})
}
