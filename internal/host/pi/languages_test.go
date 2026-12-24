package pi

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// failure is one of the fake Pi, or of what is missing to launch it.
type failure struct {
	name   string
	want   error // as errors.Is tells it apart; nil for what only is a notice
	es, en []string
	// run returns the error, if there is one, and the texts of its events.
	run func(t *testing.T, w *words.Words) (error, []string)
}

// told are the texts of the events of the conversation.
func (c *client) told() []string {
	var out []string
	for _, e := range c.events {
		if e.Type == chat.Notice || e.Type == chat.TurnEnded && e.Text != "" {
			out = append(out, e.Text)
		}
	}
	return out
}

// key is one of the catalog that was left without saying.
var key = regexp.MustCompile(`\bpi\.[a-z_]{4,}`)

func TestPiLanguages(t *testing.T) {
	// sent is a message the fake fails, and the event that tells it.
	sent := func(o Options, message string, last chat.Type) func(*testing.T, *words.Words) (error, []string) {
		return func(t *testing.T, w *words.Words) (error, []string) {
			o := o
			o.Words, o.Env = w, slices.Clone(o.Env)
			c := open(t, o)
			err := c.s.Send(message)
			if last != "" {
				c.until(ofType(last))
			}
			return err, c.told()
		}
	}
	// refused is a process that does not take the model or the permissions.
	refused := func(o Options) func(*testing.T, *words.Words) (error, []string) {
		return func(t *testing.T, w *words.Words) (error, []string) {
			o := o
			o.Words, o.Env = w, slices.Clone(o.Env)
			c := open(t, o)
			err := c.s.Ready()
			c.until(ofType(chat.Notice))
			return err, c.told()
		}
	}
	// missing is a Pi or a node that is not there to be launched.
	missing := func(packageJSON, node string) func(*testing.T, *words.Words) (error, []string) {
		return func(t *testing.T, w *words.Words) (error, []string) {
			dir := t.TempDir()
			if packageJSON != "" {
				dir, _ = npmDir(t, packageJSON)
			}
			t.Setenv("NXY_PI", "")
			t.Setenv("PATH", dir)
			lookPath = func(name string) (string, error) {
				if name != "node" {
					return exec.LookPath(name)
				}
				if node == "" {
					return "", exec.ErrNotFound
				}
				return "node", nil
			}
			nodeVersion = func(string) (string, error) { return node, nil }
			old := realNodeVersion
			t.Cleanup(func() { lookPath, nodeVersion = exec.LookPath, old })
			_, err := Open(Options{Dir: t.TempDir(), Words: w})
			return err, nil
		}
	}
	const engines = `{"version":"1.10.0","engines":{"node":">=22.19.0"}}`
	absent := filepath.Join(t.TempDir(), "extension")
	if err := os.WriteFile(absent, []byte("ausente"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []failure{
		{name: "rejected", es: []string{"Pi rechazó el mensaje: no hay modelo"}, en: []string{"Pi rejected the message: no hay modelo"},
			run: sent(Options{}, "rechazado", chat.Notice)},
		{name: "login", es: []string{"Para entrar, corré afuera", "pi auth login anthropic"}, en: []string{"To sign in, run this outside", "pi auth login anthropic"},
			run: sent(Options{}, "sin cuenta", chat.Notice)},
		{name: "crash", es: []string{"Pi se cayó (código 2): se rompió todo"}, en: []string{"Pi crashed (code 2): se rompió todo"},
			run: sent(Options{}, "caete", chat.TurnEnded)},
		{name: "death before answering", es: []string{"Pi se cayó (código 3)"}, en: []string{"Pi crashed (code 3)"},
			run: sent(Options{}, "morite", "")},
		{name: "no model", want: ErrNoModel, es: []string{"lejos/nada", "no está entre los configurados", "Elegí otro con /model."},
			en:  []string{"lejos/nada", "it is not among the configured ones", "Choose another one with /model."},
			run: refused(Options{Model: "lejos/nada"})},
		{name: "change refused", es: []string{"Pi no aceptó el cambio: Model not found"}, en: []string{"Pi did not accept the change: Model not found"},
			run: func(t *testing.T, w *words.Words) (error, []string) {
				c := open(t, Options{Words: w})
				err := c.s.SetModel("casa", "no-existe")
				c.until(ofType(chat.Notice))
				return err, c.told()
			}},
		{name: "no permissions", want: ErrNoPermissions, es: []string{"no cargó la extensión de permisos", "Sin los permisos no se manda nada"},
			en:  []string{"permissions extension of nxy did not load", "nothing is sent"},
			run: refused(Options{Env: []string{fakeExtensionVar + "=" + absent}})},
		{name: "no session file", want: ErrNoSession, es: []string{"no está el archivo de sesión de Pi: no-esta.jsonl", "nxy shell --resume"},
			en: []string{"Pi's session file is missing: no-esta.jsonl", "nxy shell --resume"},
			run: func(t *testing.T, w *words.Words) (error, []string) {
				_, err := Open(Options{Dir: t.TempDir(), Session: "no-esta.jsonl", Words: w})
				return err, nil
			}},
		{name: "no provider", want: ErrNoProvider, es: []string{"no hay ningún proveedor", "pi auth login <proveedor>"},
			en: []string{"no provider is configured", "pi auth login <provider>"},
			run: func(t *testing.T, w *words.Words) (error, []string) {
				c := open(t, Options{Words: w, Env: []string{fakeModeVar + "=sin modelos"}})
				return c.s.Preflight(), nil
			}},
		{name: "no Pi", want: ErrNoPi, es: []string{"no encontré Pi", "apuntá NXY_PI", "npm i -g"},
			en: []string{"Pi was not found", "point NXY_PI", "npm i -g"}, run: missing("", "v22.19.0")},
		{name: "old Pi", want: ErrOldPi, es: []string{"tenés 1.9.9 y hace falta", "Actualizalo con"},
			en: []string{"you have 1.9.9 and", "Update it with"}, run: missing(pkgJSON("1.9.9"), "v22.19.0")},
		{name: "no node", want: ErrNoNode, es: []string{"no encontré node", "comprobalo con: node --version"},
			en: []string{"node was not found", "check it with: node --version"}, run: missing(engines, "")},
		{name: "old node", want: ErrOldNode, es: []string{"tenés 20.11.1 y Pi pide 22.19.0"},
			en: []string{"you have 20.11.1 and Pi asks for 22.19.0"}, run: missing(engines, "v20.11.1")},
		{name: "missing programs", es: []string{"Falta ripgrep", "buscar archivos por nombre (find)", "terminal nueva"},
			en:  []string{"ripgrep is missing", "finding files by name (find)", "new terminal"},
			run: sent(Options{Env: []string{fakeModeVar + "=sin programas"}}, "hola", chat.TurnEnded)},
		{name: "bridge", es: []string{"sólo para uso propio"}, en: []string{"only for your own use"},
			run: func(t *testing.T, w *words.Words) (error, []string) {
				c := open(t, Options{Words: w, Env: []string{fakeModeVar + "=puente"}})
				if err := c.s.SetModel("claude-bridge", "opus"); err != nil {
					t.Fatal(err)
				}
				c.until(ofType(chat.Notice))
				return nil, c.told()
			}},
		{name: "cut answer, compaction and dropped line", es: []string{"La respuesta quedó cortada", "No se pudo compactar: sin cupo", "más de 16 MB"},
			en: []string{"The answer was cut off", "Could not compact: sin cupo", "over 16 MB"},
			run: func(t *testing.T, w *words.Words) (error, []string) {
				tr := translator{words: w}
				var out []string
				for _, line := range []string{
					`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"length"}}`,
					settled,
					`{"type":"compaction_end","errorMessage":"sin cupo"}`,
				} {
					for _, e := range tr.translate([]byte(line)) {
						if e.Text != "" {
							out = append(out, e.Text)
						}
					}
				}
				return nil, append(out, lineTooLong(w).Text)
			}},
	}

	es, en := words.New("es"), words.New("en")
	for _, f := range cases {
		t.Run(f.name, func(t *testing.T) {
			var troubles []chat.Trouble
			for _, l := range []struct {
				w    *words.Words
				says []string
			}{{es, f.es}, {en, f.en}} {
				err, told := f.run(t, l.w)
				if f.want != nil && !errors.Is(err, f.want) {
					t.Fatalf("%s: err = %v, want %v", l.w.Lang(), err, f.want)
				}
				said := l.w.Error(err)
				all := strings.Join(append(told, said), "\n")
				for _, s := range l.says {
					if !strings.Contains(all, s) {
						t.Errorf("%s: %q does not say %q", l.w.Lang(), all, s)
					}
				}
				if key.MatchString(all) {
					t.Errorf("%s: a key is shown: %q", l.w.Lang(), all)
				}
				// the event of an error is the text of the error
				var no *chat.Problem
				trouble := chat.Trouble("")
				if errors.As(err, &no) {
					trouble = no.Trouble
					if len(told) > 0 && !slices.Contains(told, said) {
						t.Errorf("%s: events %q, want %q", l.w.Lang(), told, said)
					}
				}
				troubles = append(troubles, trouble)
			}
			if troubles[0] != troubles[1] {
				t.Errorf("trouble = %q", troubles)
			}
		})
	}
}
