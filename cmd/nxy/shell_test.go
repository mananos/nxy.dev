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
	// nor the bridge the Pi of the machine may have; it has the search of the
	// web, so that no screen carries the warning that it is missing
	agent := t.TempDir()
	mustWrite(t, filepath.Join(agent, "settings.json"), `{"packages":["npm:pi-web-access"]}`)
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	t.Chdir(t.TempDir())
	trustHere(t, w.home)
	return w
}

func (w *shellWorld) open(args ...string) {
	w.t.Helper()
	w.start(args...)
	w.expect("Uno") // the model is named: on the line of the box, or beside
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
			w.expect("contestar") // the keys of a no that is chosen
			w.send(more)
		}
	}
	turn("uno", "\x1b[B\x1b[B\x1b[B\r", "peligroso\r")
	w.expect("no lo permitiste")
	w.expect("fin1:no:" + denied + "peligroso")
	turn("uno", "\r")
	w.expect("fin2:si")
	turn("uno", "\x1b[B\r") // the yes of before was only for that time
	w.expect("fin3:si")
	turn("uno") // no question
	w.expect("fin4:si")
	turn("dos", "\r")
	w.expect("fin5:si")

	// what is written with the permission open goes nowhere
	turn("tres")
	w.expect("comando")
	time.Sleep(time.Second)
	w.send("quiero 1 y 2 copias")
	w.send("\x11")
	time.Sleep(time.Second)
	if strings.Contains(w.s.Output(), "fin6") || strings.Contains(w.s.Output(), "copias") {
		t.Fatalf("the permission took what was typed:\n%s", w.s.Output())
	}
	w.send("\r")
	w.expect("fin6:si")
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
		w.start("--model", "falso/ninguno")
		w.expect("¿Con cuál seguimos?")
		w.showing("› Uno")
		w.send("\r")
		w.send("hola\r") // it waits for the change
		w.expect("eco:hola")
		w.quit()
	})

	t.Run("the effort asked for stays on the one chosen", func(t *testing.T) {
		w := newShellWorld(t)
		w.start("--model", "falso/ninguno", "--effort", "low")
		w.showing("› Uno")
		w.send("\r") // it brings its own level
		w.send("hola\r")
		w.expect("eco:hola")
		// the plate of the model in the panel says the level
		if got := w.s.Output(); !strings.Contains(got, "low") || strings.Contains(got, "high") {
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
	// told counts the warnings on the screen, one mark for each program: what
	// was written to the terminal has a row as many times as it was drawn again
	told := func(want int) {
		t.Helper()
		for _, mark := range []string{"(grep)", "(find)"} {
			if n := strings.Count(w.s.Shown(), mark); n != want {
				t.Fatalf("%s is %d times in %q", mark, n, w.s.Shown())
			}
		}
	}

	t.Setenv(fakeMissingVar, "1")
	w.start()
	w.showing("(grep)", "(find)")
	told(1)
	w.send("/sessions primera\r")
	w.expect("Elegí")
	time.Sleep(time.Second)
	w.send("\r")
	w.expect("eco:primera") // the other one, with its own Pi
	w.send("segunda\r")
	w.showing("eco:segunda")
	told(0) // the other chat does not say it again
	w.quit()
}

// plain runs nxy shell without a terminal, with input as what comes in.
func (w *shellWorld) plain(input string, args ...string) (code int, out, errs string) {
	w.t.Helper()
	self, err := os.Executable()
	if err != nil {
		w.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), shellWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, append([]string{"shell", "--lang", "es"}, args...)...)
	cmd.Env = append(os.Environ(), shellTestVar+"=1")
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || err != nil && !errors.As(err, &exit) {
		w.t.Fatalf("run: %v (%v), stderr %q", err, ctx.Err(), stderr.String())
	}
	return cmd.ProcessState.ExitCode(), stdout.String(), stderr.String()
}

func TestShellPlain(t *testing.T) {
	check := func(t *testing.T, code int, out, errs string, wantCode int, wantOut string, wantErrs ...string) {
		t.Helper()
		if code != wantCode || out != wantOut {
			t.Fatalf("exit %d, stdout %q, stderr %q; want %d, %q", code, out, errs, wantCode, wantOut)
		}
		for _, want := range wantErrs {
			if !strings.Contains(errs, want) {
				t.Errorf("%q does not say %q", errs, want)
			}
		}
		if strings.Contains(errs, "\x1b") {
			t.Errorf("sequences in %q", errs)
		}
	}

	t.Run("only the answer comes out, and it can be continued", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, installedPiSession(), "") // the file the fake says it goes on by
		code, out, errs := w.plain("hola\n")
		check(t, code, out, errs, 0, "eco:hola\n", "nxy shell --resume ")
		id := resumeCommand.FindStringSubmatch(errs)[1]
		code, out, errs = w.plain("dos\r\nrenglones\r\n", "--continue")
		check(t, code, out, errs, 0, "eco:dos|renglones\n", id)
		code, out, errs = w.plain("tres", "--resume", id)
		check(t, code, out, errs, 0, "eco:tres\n", id)
		if n := w.saved(); n != 1 {
			t.Fatalf("%d sessions saved", n)
		}
	})

	t.Run("what asks for permission is blocked", func(t *testing.T) {
		w := newShellWorld(t)
		code, out, errs := w.plain("corre:uno\n")
		check(t, code, out, errs, 0, "fin1:no:"+denied+"no hay una terminal para pedir permiso\n", "Bloqueado", "uno", "--no-ask")
	})

	t.Run("--no-ask lets it run", func(t *testing.T) {
		w := newShellWorld(t)
		code, out, errs := w.plain("corre:uno\n", "--no-ask")
		check(t, code, out, errs, 0, "fin1:si\n")
		if strings.Contains(errs, "Bloqueado") {
			t.Errorf("%q", errs)
		}
	})

	t.Run("a question is not waited for", func(t *testing.T) {
		w := newShellWorld(t)
		code, out, errs := w.plain("pregunta\n")
		check(t, code, out, errs, 0, "elegido:\n", "color")
	})

	t.Run("the provider fails", func(t *testing.T) {
		w := newShellWorld(t)
		code, out, errs := w.plain("limite\n")
		const told = "límite de uso o de saldo"
		check(t, code, out, errs, 1, "", told, "--model")
		if n := strings.Count(errs, told); n != 1 {
			t.Errorf("%d times in %q", n, errs)
		}
		if strings.Contains(errs, "429") {
			t.Errorf("the text of the provider in %q", errs)
		}
	})

	t.Run("what is wrong before sending", func(t *testing.T) {
		for _, c := range []struct {
			name, input string
			args        []string
			want        string
			launched    bool
		}{
			{"no message", " \n\n", nil, "no llegó ningún mensaje", false},
			{"--resume without an id", "hola\n", []string{"--resume"}, "--resume", false},
			{"a model that cannot be used", "hola\n", []string{"--model", "falso/ninguno"}, "falso/ninguno", true},
			{"a command of the shell", "/model\n", nil, "/model", true},
		} {
			t.Run(c.name, func(t *testing.T) {
				w := newShellWorld(t)
				code, out, errs := w.plain(c.input, c.args...)
				check(t, code, out, errs, 1, "", c.want)
				if _, err := os.Stat(w.lock); errors.Is(err, os.ErrNotExist) == c.launched {
					t.Errorf("launched: want %v, %v", c.launched, err)
				}
				if n := w.saved(); n != 0 {
					t.Errorf("%d sessions saved", n)
				}
			})
		}
	})

	t.Run("without a provider", func(t *testing.T) {
		w := newShellWorld(t)
		t.Setenv(fakeNoModelsVar, "1")
		code, out, errs := w.plain("hola\n")
		check(t, code, out, errs, 1, "", "/login")
	})

	t.Run("with the input on a terminal it says how, and does not wait", func(t *testing.T) {
		w := newShellWorld(t)
		redirected := filepath.Join(t.TempDir(), "out")
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		s, err := ptytest.Start([]string{self, "shell", "--lang", "es"}, []string{shellTestVar + "=1", shellOutVar + "=" + redirected}, 120, 30)
		if errors.Is(err, ptytest.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		w.s = s
		w.expect("| nxy shell")
		if code, err := s.Wait(shellWait); err != nil || code != 1 {
			t.Fatalf("exit %d, %v\n%s", code, err, s.Output())
		}
		if out, err := os.ReadFile(redirected); err != nil || len(out) != 0 {
			t.Fatalf("stdout %q, %v", out, err)
		}
		if _, err := os.Stat(w.lock); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("Pi was launched")
		}
	})
}

func TestShell(t *testing.T) {
	t.Run("message, answer and exit", func(t *testing.T) {
		w := newShellWorld(t)
		w.open()
		w.send("hola\r")
		w.expect("eco:hola")
		w.quit()
		w.expect("eco:hola") // again: the chat is left in the terminal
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

	t.Run("not in the help", func(t *testing.T) {
		if _, ok := commands["shell"]; !ok {
			t.Fatal("shell is not registered")
		}
		if strings.Contains(usage, "shell") {
			t.Fatalf("usage names shell: %q", usage)
		}
	})
}
