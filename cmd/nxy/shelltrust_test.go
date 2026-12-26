package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// trustHere leaves the current folder already trusted in the nxy of home, so
// that a shell on a terminal does not ask.
func trustHere(t *testing.T, home string) {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]any{platform.FolderKey(dir): map[string]any{"trusted": true}})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, "shell", "trust.json"), string(b))
}

// newNewWorld is a shell world whose folder nobody decided about, with an
// extension of Pi in it.
func newNewWorld(t *testing.T) *shellWorld {
	t.Helper()
	w := newShellWorld(t)
	w.undecided()
	mustWrite(t, filepath.Join(".pi", "extensions", "propia.ts"), "")
	mustWrite(t, installedPiSession(), "")
	return w
}

func (w *shellWorld) undecided() {
	w.t.Helper()
	if err := os.Remove(filepath.Join(w.home, "shell", "trust.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		w.t.Fatal(err)
	}
}

// given is what the last Pi launched was told about the trust.
func (w *shellWorld) given() []string {
	w.t.Helper()
	b, err := os.ReadFile(fakeStore(fakeCallsFile))
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for dec := json.NewDecoder(bytes.NewReader(b)); dec.More(); {
		var c fakeCall
		if err := dec.Decode(&c); err != nil {
			w.t.Fatal(err)
		}
		if c.Program == "pi" {
			out = slices.DeleteFunc(c.Args, func(a string) bool { return a != "--approve" && a != "--no-approve" })
		}
	}
	return out
}

func (w *shellWorld) told(want ...string) {
	w.t.Helper()
	if got := w.given(); !slices.Equal(got, want) {
		w.t.Errorf("Pi was given %q, want %q", got, want)
	}
}

// TestShellTrustLook: how the question of the trust looks.
func TestShellTrustLook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, "proyectos", "tienda-nueva")
	sized := func(lang string, level canvas.Level, cols, rows int, dir string, brings ...string) string {
		var out bytes.Buffer
		if got := askTrust(strings.NewReader(" S \n"), &out, words.New(lang), dir, brings, level, cols, rows); got != "s" {
			t.Errorf("answered %q", got)
		}
		return out.String()
	}
	// with a size that cannot be known it is the narrow form
	asked := func(lang string, level canvas.Level, dir string, brings ...string) string {
		return sized(lang, level, 0, 0, dir, brings...)
	}
	has := func(got string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("it lacks %q:\n%s", want, got)
			}
		}
	}
	lacks := func(got string, unwanted ...string) {
		t.Helper()
		for _, text := range unwanted {
			if strings.Contains(got, text) {
				t.Errorf("it has %q:\n%q", text, got)
			}
		}
	}

	// the name over the question, a blank row above and three spaces on the left
	name := `
   █▄  █ ▀▄ ▄▀ █   █
   █ ▀▄█  ▄▀▄   ▀█▀ 
   ▀   ▀ ▀   ▀   ▀   ▀▀
`
	question := `
   ¿Confiás en esta carpeta?
   ~/proyectos/tienda-nueva

   Trae cosas que pueden correr código en tu PC:
   · .pi/extensions

   s       Sí, cargarlas
   n       No, abrir la charla sin eso
   Enter   no, sólo por esta vez

   AGENTS.md y CLAUDE.md se leen igual en los dos casos.
   Tu respuesta queda guardada. Para cambiarla: nxy shell --trust

   › `
	narrow := name + question
	if got := asked("es", canvas.NoColor, dir, ".pi/extensions"); got != narrow {
		t.Errorf("without colors:\n%q\nwant\n%q", got, narrow)
	}
	colored := asked("es", canvas.TrueColor, dir, ".pi/extensions")
	has(colored, "\x1b[1;38;2;253;191;1m¿Confiás en esta carpeta?\x1b[0m", "\x1b[1;38;2;253;191;1m ▀▀\x1b[0m")
	if got := terminalOrders.ReplaceAllString(colored, ""); got != narrow {
		t.Errorf("colors change what is said:\n%q", got)
	}

	// beside the dog is the same text, in one column, down to where it is answered
	const column = 3 + 48 + 3
	beside := func(wide, alone string) {
		t.Helper()
		got := strings.Split(terminalOrders.ReplaceAllString(wide, ""), "\n")
		want := strings.Split(alone, "\n")
		if len(got) != len(want) {
			t.Fatalf("%d rows beside the dog, %d alone:\n%s", len(got), len(want), wide)
		}
		dog := ""
		for i := 1; i < len(got); i++ {
			r := []rune(got[i])
			if len(r) < column {
				t.Fatalf("row %d is not beside the dog: %q", i, got[i])
			}
			dog += strings.TrimSpace(string(r[:column]))
			if text := strings.TrimPrefix(want[i], "   "); string(r[column:]) != text {
				t.Errorf("row %d: %q, want %q", i, string(r[column:]), text)
			}
		}
		if dog == "" {
			t.Errorf("there is no dog:\n%s", wide)
		}
	}
	widest := 0
	for _, row := range strings.Split(narrow, "\n") {
		widest = max(widest, len([]rune(row))-3)
	}
	// the rows it takes, with the blank one above
	tall := strings.Count(narrow, "\n") + 1
	beside(sized("es", canvas.TrueColor, column+widest+1, tall, dir, ".pi/extensions"), narrow)
	beside(sized("es", canvas.Color256, 200, 60, dir, ".pi/extensions"), narrow)
	beside(sized("en", canvas.TrueColor, 120, 40, dir, ".pi/extensions"), asked("en", canvas.NoColor, dir, ".pi/extensions"))

	// narrow: no dog
	same := func(got, want string) {
		t.Helper()
		if got = terminalOrders.ReplaceAllString(got, ""); got != want {
			t.Errorf("got\n%q\nwant\n%q", got, want)
		}
	}
	same(sized("es", canvas.TrueColor, column+widest, 40, dir, ".pi/extensions"), narrow)
	// too narrow for the name
	same(sized("es", canvas.TrueColor, 20, 200, dir, ".pi/extensions"), question)
	// low: neither the dog nor the name, the question whole
	same(sized("es", canvas.TrueColor, 120, tall-1, dir, ".pi/extensions"), question)
	// rows that the terminal wraps count
	same(sized("es", canvas.TrueColor, 50, tall, dir, ".pi/extensions"), question)
	// without colors there is no dog, however big the window is
	if got := sized("es", canvas.NoColor, 200, 60, dir, ".pi/extensions"); got != narrow {
		t.Errorf("without colors and wide:\n%q", got)
	}

	// more than the dog is tall goes on in the same column
	many := []string{".pi/settings.json", ".pi/mcp.json", ".pi/extensions", ".pi/skills", ".agents/skills", ".pi/prompts", ".pi/themes", ".pi/SYSTEM.md", ".pi/APPEND_SYSTEM.md"}
	beside(sized("es", canvas.TrueColor, 120, 60, dir, many...), asked("es", canvas.NoColor, dir, many...))

	both := asked("es", canvas.NoColor, dir, ".pi/settings.json", ".pi/themes", ".agents/skills")
	has(both, "en tu PC:\n   · .pi/settings.json\n   · .agents/skills\n", "Además trae, sin código que correr:\n   · .pi/themes\n", "Sí, cargarlas")

	themes := asked("es", canvas.NoColor, dir, ".pi/themes")
	has(themes, "No trae nada que pueda correr código.", "· .pi/themes", "Sí, cargarlas")
	lacks(themes, "en tu PC")

	nothing := asked("es", canvas.NoColor, dir)
	has(nothing, "No trae nada que pueda correr código.", "Sí, cargar lo que sume después", "No, abrir la charla sin lo que sume después")
	lacks(nothing, "en tu PC", "Además", "·")
	beside(sized("es", canvas.TrueColor, 120, 40, dir), nothing)

	english := asked("en", canvas.NoColor, dir, ".pi/extensions")
	has(english, "Do you trust this folder?", "can run code on your PC:", "\n   y       Yes, load them\n", "\n   n       No, ", "\n   Enter   no, ", "AGENTS.md", "CLAUDE.md", "nxy shell --trust")

	// names that would give the terminal an order, and a folder out of the home
	outside := t.TempDir()
	dirty := asked("es", canvas.NoColor, outside+"\x1b[2J", "/arriba\x1b]0;x\a\n/.agents/skills")
	has(dirty, "\n   "+outside+"\n", "· /arriba /.agents/skills\n")
	lacks(dirty, "\x1b", "\a", " ~") // a temporary folder may have one inside: RUNNER~1

	// a folder that does not fit in the column takes the narrow form, and is said
	// whole for the terminal to wrap
	long := filepath.Join(home, strings.Repeat("larga", 60))
	wrapped := sized("es", canvas.TrueColor, 120, 60, long)
	has(wrapped, "~/"+strings.Repeat("larga", 60))
	same(wrapped, asked("es", canvas.NoColor, long))
	lacks(trustNotice(words.New("es"), folderTrust{skipped: []string{"/a\x1b[31m/b"}}), "\x1b")
}

var terminalOrders = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestShellTrust(t *testing.T) {
	const (
		asked   = "¿Confiás en esta carpeta?"
		keys    = "›"
		skipped = "no se cargó"
	)
	// ask opens, answers and waits for the chat.
	ask := func(w *shellWorld, answer string, args ...string) {
		w.t.Helper()
		w.start(args...)
		w.expect(asked)
		w.expect(keys)
		w.send(answer + "\r")
		w.expect("Uno")
	}
	// quietly opens and checks that nothing is asked.
	quietly := func(w *shellWorld, args ...string) {
		w.t.Helper()
		w.open(args...)
		if strings.Contains(w.s.Output(), asked) {
			w.t.Errorf("it asked:\n%s", w.s.Output())
		}
	}
	saidSkipped := func(w *shellWorld, want bool) {
		w.t.Helper()
		if want {
			w.showing(skipped, ".pi/extensions")
		} else if strings.Contains(w.s.Shown(), skipped) {
			w.t.Errorf("it says something was not loaded:\n%s", w.s.Shown())
		}
	}
	kept := func(w *shellWorld) bool {
		w.t.Helper()
		_, err := os.Stat(filepath.Join(w.home, "shell", "trust.json"))
		return err == nil
	}

	t.Run("a yes loads it and is not asked again", func(t *testing.T) {
		w := newNewWorld(t)
		ask(w, "s")
		for _, want := range []string{".pi/extensions", "AGENTS.md", "CLAUDE.md"} {
			if !strings.Contains(w.s.Output(), want) {
				t.Errorf("the question lacks %q:\n%s", want, w.s.Output())
			}
		}
		w.told("--approve")
		saidSkipped(w, false)
		w.quit()
		quietly(w)
		w.told("--approve")
		w.quit()
	})

	t.Run("a no opens, says what was not loaded and is not asked again", func(t *testing.T) {
		w := newNewWorld(t)
		ask(w, "n")
		w.told("--no-approve")
		saidSkipped(w, true)
		w.quit()
		quietly(w)
		w.told("--no-approve")
		saidSkipped(w, true)
		w.quit()
	})

	t.Run("Enter alone is a no for this time", func(t *testing.T) {
		w := newNewWorld(t)
		ask(w, "")
		w.told("--no-approve")
		saidSkipped(w, true)
		if kept(w) {
			t.Error("it was saved")
		}
		w.quit()
		ask(w, "s")
		w.told("--approve")
		w.quit()
	})

	t.Run("--trust asks again", func(t *testing.T) {
		w := newNewWorld(t)
		ask(w, "n")
		w.quit()
		ask(w, "s", "--trust")
		w.told("--approve")
		w.quit()
		quietly(w)
		w.told("--approve")
		w.quit()
	})

	t.Run("a folder that brings nothing is asked about too", func(t *testing.T) {
		w := newShellWorld(t)
		w.undecided()
		ask(w, "n")
		if !strings.Contains(w.s.Output(), "nada que pueda correr código") {
			t.Errorf("the question:\n%s", w.s.Output())
		}
		saidSkipped(w, false)
		w.quit()
	})

	t.Run("in English", func(t *testing.T) {
		w := newNewWorld(t)
		w.start("--lang", "en")
		w.expect("Do you trust this folder?")
		w.expect("›")
		w.send("n\r")
		w.expect("Uno")
		w.showing("not loaded", ".pi/extensions")
		w.quitSaying("again to exit")
	})

	decide := func(t *testing.T, file, content string) {
		t.Helper()
		mustWrite(t, filepath.Join(os.Getenv("PI_CODING_AGENT_DIR"), file), content)
	}
	inPi := func(t *testing.T, trusted bool) {
		t.Helper()
		dir, err := os.Getwd()
		if err == nil {
			dir, err = filepath.EvalSymlinks(dir)
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(map[string]bool{dir: trusted})
		if err != nil {
			t.Fatal(err)
		}
		decide(t, "trust.json", string(b))
	}

	t.Run("what Pi decided is respected", func(t *testing.T) {
		w := newNewWorld(t)
		inPi(t, false)
		quietly(w)
		w.told()
		saidSkipped(w, true)
		if kept(w) {
			t.Error("it was saved")
		}
		w.quit()
	})

	t.Run("the default of Pi is respected", func(t *testing.T) {
		w := newNewWorld(t)
		decide(t, "settings.json", `{"defaultProjectTrust":"always"}`)
		quietly(w)
		w.told()
		saidSkipped(w, false)
		w.quit()
	})

	t.Run("--trust over what Pi decided holds until Pi changes", func(t *testing.T) {
		w := newNewWorld(t)
		inPi(t, false)
		ask(w, "s", "--trust")
		w.told("--approve")
		w.quit()
		quietly(w)
		w.told("--approve")
		w.quit()
		inPi(t, true)
		quietly(w)
		w.told()
		w.quit()
	})

	t.Run("without a terminal it does not ask, and says it on the errors", func(t *testing.T) {
		w := newNewWorld(t)
		code, out, errs := w.plain("hola\n")
		if code != 0 || out != "eco:hola\n" {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
		}
		if !strings.Contains(errs, skipped) || !strings.Contains(errs, ".pi/extensions") || strings.Contains(errs, asked) {
			t.Errorf("stderr %q", errs)
		}
		w.told()
		if kept(w) {
			t.Error("it was saved")
		}
	})
}
