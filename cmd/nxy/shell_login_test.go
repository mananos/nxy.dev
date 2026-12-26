package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// openBridge is open with the model of the bridge, which is named.
func (w *shellWorld) openBridge() {
	w.t.Helper()
	w.start()
	w.expect("Uno")
}

// idle waits for the turn to be over: the box says again the keys of when
// nothing runs.
func (w *shellWorld) idle() {
	w.t.Helper()
	time.Sleep(500 * time.Millisecond) // the rest of the screen of the answer
	for end := time.Now().Add(shellWait); ; time.Sleep(10 * time.Millisecond) {
		got := w.s.Shown()
		if strings.LastIndex(got, "Enter envía") > strings.LastIndex(got, "Esc frena") {
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("the turn does not end: %q", got)
		}
	}
}

// secretKey is what is typed to the programs of the providers.
const secretKey = "sk-secreta-9f3b"

// calls are the runs of the fake program.
func (w *shellWorld) calls(program string) []fakeCall {
	w.t.Helper()
	b, err := os.ReadFile(fakeStore(fakeCallsFile))
	if err != nil {
		w.t.Fatal(err)
	}
	var out []fakeCall
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		var c fakeCall
		if err := json.Unmarshal(line, &c); err != nil {
			w.t.Fatal(err)
		}
		if c.Program == program {
			out = append(out, c)
		}
	}
	return out
}

// signIns are the logins run by the fake program, not its other runs.
func (w *shellWorld) signIns(program string) []fakeCall {
	w.t.Helper()
	return slices.DeleteFunc(w.calls(program), func(c fakeCall) bool {
		return !slices.Contains(c.Args, "login")
	})
}

// choose waits for the list that has text and then types each of keys.
func (w *shellWorld) choose(text string, keys ...string) {
	w.t.Helper()
	w.expect(text)
	for _, k := range keys {
		time.Sleep(500 * time.Millisecond)
		w.send(k)
	}
}

func sameFolder(t *testing.T, got, want string) {
	t.Helper()
	a, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(a, b) {
		t.Fatalf("it ran in %s, want %s", got, want)
	}
}

// noKey checks that the key typed is not on the screen nor in any file of those
// folders.
func (w *shellWorld) noKey(folders ...string) {
	w.t.Helper()
	if strings.Contains(w.s.Output(), secretKey) || strings.Contains(w.s.Raw(), secretKey) {
		w.t.Fatalf("the key is on the screen:\n%s", w.s.Output())
	}
	for _, folder := range folders {
		err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if err == nil && bytes.Contains(b, []byte(secretKey)) {
				w.t.Errorf("the key is in %s", path)
			}
			return err
		})
		if err != nil {
			w.t.Fatal(err)
		}
	}
}

// onePi checks that signing in did not launch another Pi.
func (w *shellWorld) onePi() {
	w.t.Helper()
	if n := len(w.calls("pi")); n != 1 {
		w.t.Fatalf("Pi was launched %d times", n)
	}
}

const down = "\x1b[B"

func TestShellLoginFlow(t *testing.T) {
	t.Run("a key, back to the chat and the new model", func(t *testing.T) {
		w := newShellWorld(t)
		project, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		w.open()
		w.send("hola\r")
		w.expect("eco:hola")
		w.idle() // /login is refused until the turn is over
		w.send("/login\r")
		w.choose("Nuevo (nuevo)", "nuevo", "\r")
		w.choose("Con una clave", down, down, "\r")
		w.expect("clave para key-nuevo")
		w.send(secretKey + "\r")
		w.expect("clave recibida")
		w.send("sobrante") // typed with the terminal still lent
		w.expect("Entraste a Nuevo.")
		w.send("chau\r")
		w.expect("eco:chau")
		w.send("/model\r")
		w.expect("Tres")
		time.Sleep(500 * time.Millisecond)
		w.send("\x1b")
		time.Sleep(500 * time.Millisecond)
		w.quit()
		w.howToResume()
		w.onePi()

		logins := w.signIns("pi auth")
		if len(logins) != 1 || !slices.Equal(logins[0].Args, []string{"auth", "login", "nuevo", "--api-key"}) {
			t.Fatalf("logins: %+v", logins)
		}
		sameFolder(t, logins[0].Dir, w.home)
		if key, err := os.ReadFile(fakeStore("key-nuevo")); err != nil || string(key) != secretKey {
			t.Fatalf("the program got %q, %v", key, err)
		}
		if n := w.saved(); n != 1 {
			t.Fatalf("%d sessions saved", n)
		}
		files, _ := filepath.Glob(filepath.Join(w.home, "sessions", "*", "*.jsonl"))
		chat, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"eco:hola", "eco:chau"} {
			if !bytes.Contains(chat, []byte(text)) {
				t.Fatalf("%s is not in the chat: %s", text, chat)
			}
		}
		if bytes.Contains(chat, []byte("sobrante")) {
			t.Fatalf("what was typed to the program got into the chat: %s", chat)
		}
		w.noKey(w.home, project)
	})

	t.Run("without a usable model the list opens", func(t *testing.T) {
		w := newShellWorld(t)
		w.open("--model", "falso/ninguno")
		w.showing("› Uno")
		time.Sleep(500 * time.Millisecond)
		w.send("\x1b")
		time.Sleep(500 * time.Millisecond)
		w.send("/login nuevo\r")
		w.choose("Con una clave", down, down, "\r")
		w.expect("clave para key-nuevo")
		w.send(secretKey + "\r")
		w.expect("Entraste a Nuevo.")
		w.choose("Tres", "\r")
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
		w.onePi()
	})

	t.Run("claude has one way, which is not asked", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeBridgeVar, "1")
		w.openBridge()
		w.send("/login\r")
		w.choose("Claude", "\x1b")
		time.Sleep(500 * time.Millisecond)
		w.send("/login claude-bridge\r")
		w.expect("al programa de Claude.")
		w.expect("clave para claude-in")
		w.send(secretKey + "\r")
		w.expect("Entraste a Claude.")
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
		w.onePi()

		logins := w.signIns("claude")
		if strings.Contains(w.s.Output(), "Cómo entrar a Claude") {
			t.Fatalf("it asked how:\n%s", w.s.Output())
		}
		if len(logins) != 1 || !slices.Equal(logins[0].Args, []string{"auth", "login"}) {
			t.Fatalf("logins: %+v", logins)
		}
		sameFolder(t, logins[0].Dir, w.home)
		sameFolder(t, logins[0].Config, filepath.Join(w.home, "pi", "claude"))
		w.noKey(w.home)
	})

	// after is a login that does not end well: it says said and the chat goes on
	after := func(t *testing.T, mode string, act func(*shellWorld), said string) {
		w := newShellWorld(t)
		mustWrite(t, fakeStore(fakeModeFile), mode)
		w.open()
		w.send("/login nuevo\r")
		w.choose("Con una clave", "\r")
		act(w)
		w.expect(said)
		w.send("sigo\r")
		w.expect("eco:sigo")
		w.quit()
		w.onePi()
	}

	t.Run("Ctrl+C cancels and does not close the shell", func(t *testing.T) {
		after(t, fakeModeWait, func(w *shellWorld) {
			w.expect("esperando Ctrl+C")
			time.Sleep(time.Second)
			w.send("\x03")
		}, "Cancelaste la entrada a Nuevo")
	})

	t.Run("Ctrl+C where the key is asked for", func(t *testing.T) {
		w := newShellWorld(t)
		w.open()
		w.send("/login nuevo\r")
		w.choose("Con una clave", down, down, "\r")
		w.expect("clave para key-nuevo")
		w.send("\x03")
		w.expect("se canceló o falló, código 1")
		w.send("sigo\r")
		w.expect("eco:sigo")
		w.quit()
		w.onePi()
	})

	t.Run("the program fails", func(t *testing.T) {
		after(t, fakeModeFail, func(*shellWorld) {}, "se canceló o falló, código 3")
	})

	t.Run("the program is not there", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeBridgeVar, "1")
		// only the folder of the fake node, without its claude
		bin, _, _ := strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator))
		claudes, err := filepath.Glob(filepath.Join(bin, "claude*"))
		if err != nil || len(claudes) != 1 {
			t.Fatal(claudes, err)
		}
		if err := os.Remove(claudes[0]); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		w.openBridge()
		w.send("/login claude-bridge\r")
		// the warning starts where the box does and may be cut between those words
		w.shows("the program that is missing", func(screen string) bool {
			return strings.Contains(strings.Join(strings.Fields(screen), " "), "encontré claude")
		})
		w.send("sigo\r")
		w.expect("eco:sigo")
		w.quit()
		w.onePi()
	})
}

// TestShellLoginExpired: a message rejected by an expired session sends to
// /login, and it is back in the box once signed in, without being sent.
func TestShellLoginExpired(t *testing.T) {
	const message = "expirada" // the fake rejects it until signed in
	w := newShellWorld(t)
	w.open()
	w.send(message + "\r")
	w.expect("Para entrar, usá /login falso")
	time.Sleep(500 * time.Millisecond)
	w.send(strings.Repeat("\x7f", len(message))) // the box is cleared to write the command
	time.Sleep(500 * time.Millisecond)
	w.send("/login falso\r")
	w.expect("clave para key-falso")
	w.send(secretKey + "\r")
	w.expect("Entraste a Falso.")
	time.Sleep(time.Second)
	if strings.Contains(w.s.Output(), "eco:") {
		t.Fatalf("it was sent by itself:\n%s", w.s.Output())
	}
	w.send("\r")
	w.expect("eco:" + message)
	w.quit()
	w.onePi()
}

func TestShellNoProvider(t *testing.T) {
	const (
		title = "Entrar a un proveedor"
		next  = "/login para entrar o /exit para salir"
	)
	// talk chooses the model of "nuevo", once signed in, and talks with it
	talk := func(w *shellWorld) {
		w.expect("Entraste a Nuevo.")
		w.choose("Tres", "\r")
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
		w.onePi()
	}
	withKey := func(w *shellWorld) {
		w.choose("Con una clave", down, down, "\r")
		w.expect("clave para key-nuevo")
		w.send(secretKey + "\r")
	}

	t.Run("Esc leaves the shell open", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeNoModelsVar, "1")
		w.start()
		w.resize(150, 44) // what is next is seen in one row
		w.expect("No hay ningún proveedor listo")
		w.choose(title, "\x1b")
		w.expect(next)
		time.Sleep(500 * time.Millisecond)
		w.send("/login nuevo\r")
		withKey(w)
		talk(w)
	})

	t.Run("signing in from the list offered", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeNoModelsVar, "1")
		w.start()
		w.showing("› Falso") // without a model, on the first
		w.choose("Nuevo (nuevo)", "nuevo", "\r")
		withKey(w)
		talk(w)
	})

	t.Run("resuming without models, the sessions and then the models", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, os.Getenv("NXY_PI")+".jsonl", "") // the file the fake says it goes on by
		w.open()
		w.send("antes\r")
		w.expect("eco:antes")
		w.quit()

		t.Setenv(fakeNoModelsVar, "1")
		w.start("--resume")
		w.choose("Nuevo (nuevo)", "nuevo", "\r")
		withKey(w)
		w.expect("Entraste a Nuevo.")
		w.choose("Elegí la charla", "\x1b")
		w.choose("Tres", "\r")
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
	})

	t.Run("the bridge signed out, also going on with a chat", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeBridgeVar, fakeBridgeOnly)
		mustWrite(t, os.Getenv("NXY_PI")+".jsonl", "") // the file the fake says it goes on by
		// the list starts on the provider of the model, and Enter goes to its
		// program
		const claude = "› Claude"
		w.start()
		w.showing(claude)
		time.Sleep(500 * time.Millisecond)
		w.send("\x1b")
		time.Sleep(500 * time.Millisecond)
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()

		w.start("--continue")
		w.expect("eco:hola")
		w.showing(claude)
		time.Sleep(500 * time.Millisecond)
		w.send("\r")
		w.expect("clave para claude-in")
		w.send(secretKey + "\r")
		w.expect("Entraste a Claude.")
		w.send("chau\r")
		w.expect("eco:chau")
		w.quit()
	})
}

// TestShellOpenSlowClaude: opening does not wait for claude after Pi, and a hung
// one does not hold back a chat of another provider nor outlives the shell.
func TestShellOpenSlowClaude(t *testing.T) {
	t.Run("only the bridge: both at once", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeBridgeVar, fakeBridgeOnly)
		t.Setenv(fakeSlowVar, fakeSlowMeet)
		w.openBridge()
		w.send("hola\r")
		w.expect("eco:hola")
		if strings.Contains(w.s.Output(), "No hay ningún proveedor listo") {
			t.Fatalf("signed in:\n%s", w.s.Output())
		}
		w.quit()
		w.onePi()
	})

	t.Run("another provider and claude hung", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeSlowVar, fakeSlowHang)
		w.open()
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
		w.onePi()
		if !fakeSaved(fakeClaudeMark) {
			t.Fatal("claude did not start")
		}
		lock, err := platform.TryLock(fakeStore(fakeClaudeLock))
		if err != nil {
			t.Fatalf("claude is still alive: %v", err)
		}
		_ = lock.Unlock()
	})
}
