package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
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

// TestShellTrustLook: what the question of the trust says, and how it takes
// each size of a window.
func TestShellTrustLook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, "proyectos", "tienda-nueva")

	rows := func(lang string, level canvas.Level, cols, height int, dir string, brings ...string) []string {
		c := trustChoosing(nil, words.New(lang), dir, brings, level)
		if c.Marked != trustLater {
			t.Errorf("it comes with %d marked", c.Marked)
		}
		q := &render.Question{Words: c.Words, NoColor: c.NoColor, Text: c.Text, Options: c.Options, Chosen: c.Marked, EscKeys: c.EscKeys}
		var out []string
		for _, r := range q.Rows(cols, height) {
			row := ""
			for _, cell := range r {
				row += cell.Text
				if level == canvas.NoColor && (cell.Style.Fg != 0 || cell.Style.Bg != 0) {
					t.Errorf("color without colors: %q", cell.Text)
				}
			}
			out = append(out, strings.TrimRight(row, " "))
		}
		if len(out) > height {
			t.Errorf("%d rows on %d:\n%s", len(out), height, strings.Join(out, "\n"))
		}
		return out
	}
	screen := func(lang string, level canvas.Level, cols, height int, dir string, brings ...string) string {
		return strings.Join(rows(lang, level, cols, height, dir, brings...), "\n")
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

	// the name over the question, the options and their keys, with the big dog
	// at their left, also without colors
	want := `
▀▄   █▄  █ ▀▄ ▄▀ █   █
 ▄▀  █ ▀▄█  ▄▀▄   ▀█▀
▀    ▀   ▀ ▀   ▀   ▀   ▀▀

¿Confiás en esta carpeta?
~/proyectos/tienda-nueva

Trae cosas que pueden correr código en tu PC:
· .pi/extensions

AGENTS.md y CLAUDE.md se leen igual, elijas lo que elijas.
El sí y el no quedan guardados. Para cambiarlos: nxy shell --trust

  Sí, cargarlas
  No, abrir la charla sin eso
› Ahora no, preguntame la próxima vez

↑↓ elegir    Enter confirmar    Esc ahora no`
	text := func(r [][]canvas.Cell, y int) (out string) {
		for _, c := range r[y] {
			out += c.Text
		}
		return out
	}
	const left = 3 + 41 + 3 // the margin, the big dog and the margin again
	var side []string
	for y, row := range rows("es", canvas.NoColor, 120, 40, dir, ".pi/extensions") {
		r := []rune(row)
		beside := ""
		if len(r) > left {
			beside = string(r[left:])
		}
		side = append(side, beside)
		dog := ""
		if y >= 1 && y <= 23 {
			dog = text(render.Dogs(true)[0], y-1)
		}
		if got := strings.TrimRight(string(r[min(len(r), 3):min(len(r), left)]), " "); got != strings.TrimRight(dog, " ") {
			t.Errorf("row %d of the dog without colors: %q, want %q", y, got, dog)
		}
	}
	if got := strings.TrimRight(strings.Join(side, "\n"), "\n"); got != want {
		t.Errorf("without colors:\n%q\nwant\n%q", got, want)
	}

	// the biggest dog that fits, whole, or none
	dog := func(got []string) string {
		all := strings.Join(got, "\n")
		braille := 0
		for _, row := range got {
			if strings.ContainsFunc(row, func(r rune) bool { return r >= 0x2800 && r <= 0x28ff }) {
				braille++
			}
		}
		if braille == 0 {
			return "none"
		}
		for i, art := range render.Dogs(true) {
			whole, of := true, 0
			for y := range art {
				if row := strings.TrimSpace(text(art, y)); row != "" {
					of++
					whole = whole && strings.Contains(all, row)
				}
			}
			if whole && of == braille {
				return []string{"big", "medium", "small"}[i]
			}
		}
		return "part"
	}
	for _, level := range []canvas.Level{canvas.TrueColor, canvas.NoColor} {
		for _, c := range []struct {
			cols int
			want string
		}{{200, "big"}, {84, "medium"}, {70, "small"}, {60, "none"}} {
			got := rows("es", level, c.cols, 60, dir, ".pi/extensions")
			if is := dog(got); is != c.want {
				t.Errorf("%d columns: %s, want %s:\n%s", c.cols, is, c.want, strings.Join(got, "\n"))
			}
		}
		for _, cols := range []int{20, 40, 60, 90, 100, 110, 140, 200} {
			for _, height := range []int{6, 10, 14, 20, 24, 30, 45, 60} {
				got := rows("es", level, cols, height, dir, ".pi/extensions")
				if is := dog(got); is == "part" {
					t.Errorf("%dx%d: part of a dog:\n%s", cols, height, strings.Join(got, "\n"))
				}
				for _, r := range got {
					if canvas.Width(r) > cols {
						t.Errorf("%dx%d: a row does not fit: %q", cols, height, r)
					}
				}
				// the options stay in sight
				if height >= 10 && cols >= 60 {
					has(strings.Join(got, "\n"), "Sí, cargarlas", "No, abrir la charla sin eso", "› Ahora no", "Esc")
				}
			}
		}
	}

	// narrow: the words go on in the next row
	narrow := strings.Join(strings.Fields(screen("es", canvas.NoColor, 30, 60, dir, ".pi/extensions")), " ")
	has(narrow, "AGENTS.md y CLAUDE.md se leen igual, elijas lo que elijas.", "Para cambiarlos: nxy shell --trust", "preguntame la próxima vez")

	// low: the text is gone through, with the options in sight
	low := screen("es", canvas.NoColor, 100, 12, dir, ".pi/extensions")
	has(low, "¿Confiás en esta carpeta?", "sin mostrar", "› Ahora no", "PgUp/PgDn")

	asked := func(lang string, brings ...string) string {
		var out []string // what is beside the big dog, with the margin of the question
		for _, row := range rows(lang, canvas.NoColor, 150, 60, dir, brings...) {
			r := []rune(row)
			if len(r) > left {
				row = "   " + string(r[left:])
			} else {
				row = ""
			}
			out = append(out, row)
		}
		return strings.Join(out, "\n")
	}
	both := asked("es", ".pi/settings.json", ".pi/themes", ".agents/skills")
	has(both, "en tu PC:\n   · .pi/settings.json\n   · .agents/skills\n", "Además trae, sin código que correr:\n   · .pi/themes\n", "Sí, cargarlas")

	themes := asked("es", ".pi/themes")
	has(themes, "No trae nada que pueda correr código.", "· .pi/themes", "Sí, cargarlas")
	lacks(themes, "en tu PC")

	nothing := asked("es")
	has(nothing, "No trae nada que pueda correr código.", "Sí, cargar lo que sume después", "No, abrir la charla sin lo que sume después")
	lacks(nothing, "en tu PC", "Además", "   · ")

	english := asked("en", ".pi/extensions")
	has(english, "Do you trust this folder?", "can run code on your PC:", "Yes, load them", "No, open the chat without that", "› Not now, ask me next time", "Esc not now", "AGENTS.md", "CLAUDE.md", "nxy shell --trust")

	// names that would give the terminal an order
	outside := t.TempDir()
	dirty := screen("es", canvas.NoColor, 200, 60, outside+"\x1b[2J", "/arriba\x1b]0;x\a\n/.agents/skills")
	has(dirty, "· /arriba /.agents/skills\n")
	lacks(dirty, "\x1b", "\a")
	lacks(trustNotice(words.New("es"), folderTrust{skipped: []string{"/a\x1b[31m/b"}}), "\x1b")
}

func TestShellTrust(t *testing.T) {
	const (
		asked   = "¿Confiás en esta carpeta?"
		keys    = "Esc ahora no"
		skipped = "no se cargó"
		// how to get to each option from the one it comes with
		yes, no, later = "\x1b[A\x1b[A", "\x1b[A", ""
	)
	// seen waits for the question and for its keys to be taken.
	seen := func(w *shellWorld, texts ...string) {
		w.t.Helper()
		w.showing(texts...)
		time.Sleep(700 * time.Millisecond)
	}
	// ask opens, chooses and waits for the chat.
	ask := func(w *shellWorld, answer string, args ...string) {
		w.t.Helper()
		w.start(args...)
		seen(w, asked, keys)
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
		ask(w, yes)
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
		ask(w, no)
		w.told("--no-approve")
		saidSkipped(w, true)
		w.quit()
		quietly(w)
		w.told("--no-approve")
		saidSkipped(w, true)
		w.quit()
	})

	t.Run("Enter alone is not now", func(t *testing.T) {
		w := newNewWorld(t)
		ask(w, later)
		w.told("--no-approve")
		saidSkipped(w, true)
		if kept(w) {
			t.Error("it was saved")
		}
		w.quit()
		ask(w, yes)
		w.told("--approve")
		w.quit()
	})

	t.Run("Esc is not now, and typing does nothing", func(t *testing.T) {
		w := newNewWorld(t)
		w.start()
		seen(w, asked, keys)
		w.send("s")
		time.Sleep(200 * time.Millisecond)
		w.send("\x1b")
		w.expect("Uno")
		w.told("--no-approve")
		saidSkipped(w, true)
		if kept(w) {
			t.Error("it was saved")
		}
		w.quit()
	})

	t.Run("Ctrl+C leaves without opening", func(t *testing.T) {
		w := newNewWorld(t)
		w.start()
		seen(w, asked, keys)
		w.send("\x03")
		if code, err := w.s.Wait(shellWait); err != nil || code != 0 {
			t.Fatalf("exit %d, %v\n%s", code, err, w.s.Output())
		}
		if kept(w) {
			t.Error("it was saved")
		}
		if strings.Contains(w.s.Output(), "Uno") {
			t.Errorf("the chat opened:\n%s", w.s.Output())
		}
	})

	t.Run("it is drawn again with the window", func(t *testing.T) {
		w := newNewWorld(t)
		w.start()
		w.resize(150, 45)
		seen(w, asked, keys)
		w.resize(60, 14)
		w.showing("sin mostrar", "Sí, cargarlas", "› Ahora no")
		w.resize(150, 45)
		w.showing(asked, ".pi/extensions", "nxy shell --trust", "› Ahora no")
		w.send("\x1b")
		w.expect("Uno")
		w.quit()
	})

	t.Run("--trust asks again", func(t *testing.T) {
		w := newNewWorld(t)
		ask(w, no)
		w.quit()
		ask(w, yes, "--trust")
		w.told("--approve")
		w.quit()
		quietly(w)
		w.told("--approve")
		w.quit()
	})

	t.Run("a folder that brings nothing is asked about too", func(t *testing.T) {
		w := newShellWorld(t)
		w.undecided()
		ask(w, no)
		if !strings.Contains(w.s.Output(), "nada que pueda correr código") {
			t.Errorf("the question:\n%s", w.s.Output())
		}
		saidSkipped(w, false)
		w.quit()
	})

	t.Run("in English", func(t *testing.T) {
		w := newNewWorld(t)
		w.start("--lang", "en")
		seen(w, "Do you trust this folder?", "Esc not now")
		w.send(no + "\r")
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
		decide(t, "settings.json", `{"defaultProjectTrust":"always","packages":["npm:pi-web-access"]}`)
		quietly(w)
		w.told()
		saidSkipped(w, false)
		w.quit()
	})

	t.Run("--trust over what Pi decided holds until Pi changes", func(t *testing.T) {
		w := newNewWorld(t)
		inPi(t, false)
		ask(w, yes, "--trust")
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
