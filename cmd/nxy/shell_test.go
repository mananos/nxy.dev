package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/ptytest"
)

const shellWait = 30 * time.Second

// denied is what the engine is told, in Spanish, before the reason of a no.
const denied = "La persona no dio permiso para usar esta herramienta: "

type shellWorld struct {
	t          *testing.T
	s          *ptytest.Session
	home, lock string
}

// newShellWorld is an empty folder, home of nxy and fake Pi.
func newShellWorld(t *testing.T) *shellWorld {
	t.Helper()
	w := &shellWorld{t: t, home: t.TempDir(), lock: installFakePi(t)}
	t.Setenv("NXY_HOME", w.home)
	t.Chdir(t.TempDir())
	return w
}

func (w *shellWorld) open(args ...string) {
	w.t.Helper()
	w.start(args...)
	w.expect("falso") // the line below is there
}

// start is open without waiting for anything.
func (w *shellWorld) start(args ...string) {
	w.t.Helper()
	self, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	// in Spanish whatever the language of the machine; a later --lang wins
	s, err := ptytest.Start(append([]string{self, "shell", "--lang", "es"}, args...), []string{shellTestVar + "=1"}, 120, 30)
	if errors.Is(err, ptytest.ErrUnsupported) {
		w.t.Skip(err)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(s.Close)
	w.s = s
}

func (w *shellWorld) expect(text string) {
	w.t.Helper()
	if err := w.s.Expect(text, shellWait); err != nil {
		w.t.Fatal(err)
	}
}

func (w *shellWorld) send(text string) {
	w.t.Helper()
	if err := w.s.Send(text); err != nil {
		w.t.Fatal(err)
	}
}

// quit leaves with Ctrl+C twice and checks that Pi is gone.
func (w *shellWorld) quit() {
	w.t.Helper()
	w.quitSaying("otra")
}

// quitSaying is quit in the language whose hint to leave has that in it.
func (w *shellWorld) quitSaying(hint string) {
	w.t.Helper()
	w.send("\x03")
	w.expect(hint)
	w.send("\x03")
	if code, err := w.s.Wait(shellWait); err != nil || code != 0 {
		w.t.Fatalf("exit %d, %v\n%s", code, err, w.s.Output())
	}
	for _, path := range []string{w.lock, w.lock + "2"} {
		lock, err := platform.TryLock(path)
		if err != nil {
			w.t.Fatalf("Pi is still alive: %v", err)
		}
		_ = lock.Unlock()
	}
}

// howToResume waits for the command told at the end and returns its session.
func (w *shellWorld) howToResume() string {
	w.t.Helper()
	w.expect("nxy shell --resume ")
	for end := time.Now().Add(shellWait); ; time.Sleep(10 * time.Millisecond) {
		if m := resumeCommand.FindStringSubmatch(w.s.Output()); m != nil {
			return m[1]
		}
		if time.Now().After(end) {
			w.t.Fatalf("no session to resume:\n%s", w.s.Output())
		}
	}
}

var resumeCommand = regexp.MustCompile(`nxy shell --resume (\d{8}-\d{6}-[0-9a-f]{8})`)

func TestShellSessions(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, os.Getenv("NXY_PI")+".jsonl", "") // the file the fake says it goes on by
	w.open()
	w.send("primera\r")
	w.expect("eco:primera")
	w.quit()
	id := w.howToResume()

	w.start("--continue")
	w.expect("eco:primera")
	w.send("segunda\r")
	w.expect("eco:segunda")
	w.quit()
	if got := w.howToResume(); got != id {
		t.Fatalf("resume %s, want %s", got, id)
	}

	w.start("--resume", id)
	w.expect("eco:segunda")
	w.quit()

	w.start("--resume")
	w.expect("primera")
	w.send("\r")
	w.expect("eco:segunda")
	w.send("tercera\r")
	w.expect("eco:tercera")
	w.quit()
	if got := w.howToResume(); got != id {
		t.Fatalf("resume %s, want %s", got, id)
	}
	if n := w.saved(); n != 1 {
		t.Fatalf("%d sessions saved", n)
	}
}

func TestShellNothingToContinue(t *testing.T) {
	w := newShellWorld(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s, err := ptytest.Start([]string{self, "shell", "--lang", "es", "--continue"}, []string{shellTestVar + "=1"}, 120, 30)
	if errors.Is(err, ptytest.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	w.s = s
	w.expect("no hay charlas")
	if code, err := s.Wait(shellWait); err != nil || code != 1 {
		t.Fatalf("exit %d, %v\n%s", code, err, s.Output())
	}
}

func (w *shellWorld) saved() int {
	w.t.Helper()
	files, err := filepath.Glob(filepath.Join(w.home, "sessions", "*", "*.jsonl"))
	if err != nil {
		w.t.Fatal(err)
	}
	return len(files)
}

func TestShellAsk(t *testing.T) {
	w := newShellWorld(t)
	w.open()
	// turn runs a command of the fake Pi and, if it asks, types the answer
	turn := func(command string, keys ...string) {
		t.Helper()
		w.send("corre:" + command + "\r")
		if len(keys) == 0 {
			return
		}
		w.expect("comando") // what a yes in this chat covers
		time.Sleep(time.Second)
		w.send(keys[0])
		for _, more := range keys[1:] {
			w.expect("Motivo")
			w.send(more)
		}
	}
	turn("uno", "3\r", "peligroso\r")
	w.expect("no lo permitiste")
	w.expect("fin1:no:" + denied + "peligroso")
	turn("uno", "1\r")
	w.expect("fin2:si")
	turn("uno", "2\r") // the yes of before was only for that time
	w.expect("fin3:si")
	turn("uno") // no question
	w.expect("fin4:si")
	turn("dos", "1\r")
	w.expect("fin5:si")

	// a message written with the permission open waits in the queue
	turn("tres")
	w.expect("comando")
	time.Sleep(time.Second)
	w.send("quiero 1 y 2 copias\r")
	w.expect("en cola: quiero 1 y 2 copias")
	w.send("1 momento\r")
	w.expect("en cola: 1 momento")
	if strings.Contains(w.s.Output(), "fin6") {
		t.Fatalf("a message answered the permission:\n%s", w.s.Output())
	}
	w.send("1\r")
	w.expect("fin6:si")
	w.expect("eco:quiero 1 y 2 copias")
	w.expect("eco:1 momento")
	w.quit()
}

func TestShellModelFlag(t *testing.T) {
	t.Run("a configured one opens straight", func(t *testing.T) {
		w := newShellWorld(t)
		w.open("--model", "falso/uno", "--effort", "off")
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
	})

	t.Run("one that is not configured opens the list", func(t *testing.T) {
		w := newShellWorld(t)
		w.open("--model", "falso/ninguno")
		w.expect("Elegí el modelo")
		w.expect("→ uno")
		w.send("\r")
		w.send("hola\r") // it waits for the change
		w.expect("eco:hola")
		w.quit()
	})

	t.Run("the effort asked for stays on the one chosen", func(t *testing.T) {
		w := newShellWorld(t)
		w.open("--model", "falso/ninguno", "--effort", "low")
		w.expect("→ uno")
		w.send("\r") // it brings its own level
		w.send("hola\r")
		w.expect("eco:hola")
		w.expect("effort low")
		if strings.Contains(w.s.Output(), "effort high") {
			t.Fatalf("the level of the model took over: %q", w.s.Output())
		}
		w.quit()
	})
}

func TestShellSearchTools(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, os.Getenv("NXY_PI")+".jsonl", "") // the file the fake says it goes on by
	w.open()
	w.send("primera\r")
	w.expect("eco:primera")
	w.quit()
	// told counts the warnings on the terminal, one mark for each program
	told := func() {
		t.Helper()
		for _, mark := range []string{"(grep)", "(find)"} {
			if n := strings.Count(w.s.Output(), mark); n != 1 {
				t.Fatalf("%s is %d times in %q", mark, n, w.s.Output())
			}
		}
	}

	t.Setenv(fakeMissingVar, "1")
	w.start()
	w.expect("(find)")
	told()
	w.send("/sessions primera\r")
	w.expect("Elegí")
	time.Sleep(time.Second)
	w.send("\r")
	w.expect("eco:primera") // the other one, with its own Pi
	w.send("segunda\r")
	w.expect("eco:segunda")
	told()
	w.quit()
}

func TestShell(t *testing.T) {
	t.Run("message, answer and exit", func(t *testing.T) {
		w := newShellWorld(t)
		w.open()
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
		if n := w.saved(); n != 1 {
			t.Fatalf("%d sessions saved", n)
		}
	})

	t.Run("a paste of several lines is not sent until Enter", func(t *testing.T) {
		w := newShellWorld(t)
		w.open()
		if !strings.Contains(w.s.Raw(), "\x1b[?2004h") {
			t.Fatalf("bracketed paste is not asked for: %q", w.s.Raw())
		}
		w.send("\x1b[200~alfa\rbeta\x1b[201~")
		w.expect("beta")
		w.send("\r")
		w.expect("eco:alfa|beta")
		w.quit()
		for end := time.Now().Add(shellWait); !strings.Contains(w.s.Raw(), "\x1b[?2004l"); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("bracketed paste is left on: %q", w.s.Raw())
			}
		}
	})

	t.Run("esc stops and gives back what was queued", func(t *testing.T) {
		w := newShellWorld(t)
		w.open()
		w.send("largo\r")
		w.expect("trabajando")
		w.send("encolado\r")
		w.expect("encolado")
		w.send("\x1b")
		w.expect("Frenado.")
		w.send("\r")
		w.expect("eco:encolado")
		w.quit()
	})

	t.Run("leaves with a Pi that does not answer", func(t *testing.T) {
		w := newShellWorld(t)
		w.open()
		w.send("colgado\r")
		w.expect("colgadisimo")
		w.quit()
	})

	t.Run("an empty conversation is not kept", func(t *testing.T) {
		w := newShellWorld(t)
		w.open("--no-ask")
		if !strings.Contains(w.s.Output(), "permisos") { // on the same line, before the model
			t.Fatalf("it does not say that it will not ask: %q", w.s.Output())
		}
		w.quit()
		if n := w.saved(); n != 0 {
			t.Fatalf("%d sessions saved", n)
		}
	})

	t.Run("without a terminal it says so and does not hang", func(t *testing.T) {
		w := newShellWorld(t)
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), shellWait)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "shell", "--lang", "es")
		cmd.Env = append(os.Environ(), shellTestVar+"=1")
		cmd.Stdin = strings.NewReader("hola\n")
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err = cmd.Run()
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("run: %v (%v), stderr %q", err, ctx.Err(), errb.String())
		}
		if !strings.Contains(errb.String(), "terminal") || out.Len() != 0 {
			t.Fatalf("stdout %q, stderr %q", out.String(), errb.String())
		}
		if _, err := os.Stat(w.lock); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("Pi was launched")
		}
	})

	t.Run("not in the help", func(t *testing.T) {
		if _, ok := commands["shell"]; !ok {
			t.Fatal("shell is not registered")
		}
		if strings.Contains(usage, "shell") {
			t.Fatalf("usage names shell: %q", usage)
		}
	})
}
