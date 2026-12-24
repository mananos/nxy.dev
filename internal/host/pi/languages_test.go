package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/version"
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

// TestClearerEnglish: three sentences that are said whole, in both languages.
func TestClearerEnglish(t *testing.T) {
	nodeVersion = func(string) (string, error) { return "v20.11.1", nil }
	t.Cleanup(func() { nodeVersion = realNodeVersion })
	old := checkNode("node", ">=22.19.0")

	for _, l := range []struct{ lang, login, bridge, page, node string }{
		{
			lang:   "es",
			login:  "Para entrar, corré afuera (o poné su clave en el entorno):",
			bridge: "Para entrar, corré afuera:",
			page:   "Cómo instalarlo está en:",
			node:   "tenés 20.11.1 y Pi pide 22.19.0 o mayor",
		},
		{
			lang:   "en",
			login:  "To sign in, run this outside nxy shell (or put its key in the environment):",
			bridge: "To sign in, run this outside nxy shell:",
			page:   "Install instructions:",
			node:   "you have 20.11.1 and Pi needs 22.19.0 or newer",
		},
	} {
		w := words.New(l.lang)
		for model, head := range map[string]string{"anthropic/x": l.login, "claude-bridge/opus": l.bridge} {
			got, _, _ := strings.Cut(withLogin(w, "", model, "home", "linux"), "\n")
			if got != head {
				t.Errorf("%s %s: %q, want %q", l.lang, model, got, head)
			}
		}
		if got := searchNotice(w, "linux", "", []string{"rg"}); !slices.Contains(strings.Split(got, "\n"), chat.Command+programs["rg"].page) ||
			!strings.Contains(got, " "+l.page+"\n") {
			t.Errorf("%s: %q does not say %q", l.lang, got, l.page)
		}
		if got := w.Error(old); !strings.HasSuffix(got, ": "+l.node) {
			t.Errorf("%s: %q, want it to end with %q", l.lang, got, l.node)
		}
	}
}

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
			en: []string{"you have 20.11.1 and Pi needs 22.19.0"}, run: missing(engines, "v20.11.1")},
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

// aboutLanguage is what would tell Pi in which language to answer.
var aboutLanguage = regexp.MustCompile(`(?i)idioma|español|inglés|castellano|language|spanish|english|--lang`)

func TestPermissionLanguages(t *testing.T) {
	no := false
	type texts struct {
		lang, denied, why, unknown, secrets, hidden, unchecked, asks string
	}
	both := []texts{
		{
			lang:      "es",
			denied:    "La persona no dio permiso para usar esta herramienta",
			why:       "La persona no dio permiso para usar esta herramienta: mejor no",
			unknown:   "nxy bloqueó esta herramienta: no se puede saber qué archivo es, y puede guardar claves",
			secrets:   "nxy bloqueó esta herramienta: .env guarda claves, y esos archivos no se leen, ni se buscan, ni se editan",
			hidden:    "nxy ocultó resultados de archivos con claves: .env",
			unchecked: "nxy no pudo revisar lo encontrado: no se muestra nada.",
			asks:      "nxy pide permiso antes de cada herramienta que no sea leer o buscar",
		},
		{
			lang:      "en",
			denied:    "The user did not give permission to use this tool",
			why:       "The user did not give permission to use this tool: mejor no",
			unknown:   "nxy blocked this tool: there is no way to tell which file this is, and it may hold secrets",
			secrets:   "nxy blocked this tool: .env holds secrets, and files like that are never read, searched or edited",
			hidden:    "nxy hid results from files with secrets: .env",
			unchecked: "nxy could not check the results, so nothing is shown.",
			asks:      "nxy asks for permission before any tool other than reading and searching",
		},
	}

	// what Pi was given in each language: its arguments and its messages
	var given []string
	for _, l := range both {
		t.Run(l.lang, func(t *testing.T) {
			c := open(t, Options{Words: words.New(l.lang)})
			// want checks what the last verdict says
			want := func(what, text string) {
				t.Helper()
				var v struct{ Reason, Text string }
				all := c.verdicts()
				if len(all) == 0 || json.Unmarshal([]byte(all[len(all)-1]), &v) != nil {
					t.Fatalf("%s: verdicts = %q", what, all)
				}
				if got := v.Reason + v.Text; got != text {
					t.Errorf("%s: %q, want %q", what, got, text)
				}
			}
			c.answerAsk("bash", ls, chat.Answer{Confirmed: &no})
			want("no", l.denied)
			c.answerAsk("bash", ls, chat.Answer{Confirmed: &no, Value: "mejor no"})
			want("no with a reason", l.why)
			c.free("read", `{"path":7}`)
			want("unknown file", l.unknown)
			c.free("read", `{"path":".env"}`)
			want("file with keys", l.secrets)
			c.send("salida .env:1: CLAVE=1")
			c.turn()
			want("hidden results", l.hidden)

			var sent []string
			own := ""
			for _, e := range c.received() {
				if e.Argv != nil {
					own = e.Words
				}
				if e.Type == "prompt" || e.Type == "steer" {
					sent = append(sent, e.Type+" "+e.Message)
				}
			}
			for _, s := range []string{l.denied, l.unchecked, l.asks} {
				if !strings.Contains(own, s) {
					t.Errorf("NXY_WORDS = %q, without %q", own, s)
				}
			}
			all := fmt.Sprintf("%q %q", c.launches(), sent)
			if aboutLanguage.MatchString(all) {
				t.Errorf("Pi is told of the language: %s", all)
			}
			given = append(given, all)
		})
	}
	if len(given) != 2 || given[0] != given[1] {
		t.Errorf("Pi was not given the same: %q", given)
	}

	t.Run("the extension says what nxy gives it", func(t *testing.T) {
		node, err := exec.LookPath("node")
		if err != nil {
			t.Skip("sin node")
		}
		v, err := exec.Command(node, "--version").Output()
		if err != nil || version.Compare(strings.TrimPrefix(strings.TrimSpace(string(v)), "v"), "22.19.0") < 0 {
			t.Skipf("node %s no lee TypeScript", v)
		}
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "nxy.mts"), string(extensionSource))
		module := filepath.Join(dir, "node_modules", "@earendil-works", "pi-coding-agent")
		writeFile(t, filepath.Join(module, "package.json"), `{"type":"module","main":"index.js"}`)
		writeFile(t, filepath.Join(module, "index.js"), `export const getAgentDir = () => "sin-carpeta";`)
		writeFile(t, filepath.Join(dir, "probar.mjs"), `
const all = {};
const out = {};
(await import("./nxy.mts")).default({
	registerCommand(name, command) { out.command = name; out.description = command.description; },
	getActiveTools: () => [],
	getAllTools: () => [],
	setActiveTools() {},
	on: (name, h) => (all[name] ??= []).push(h),
});
const call = async (name, event, answer) => {
	const ctx = { cwd: ".", ui: { input: async () => answer } };
	let last;
	for (const h of all[name]) last = await h(event, ctx);
	return last;
};
const tool = { toolCallId: "1", toolName: "bash", input: {} };
const grep = { toolCallId: "1", toolName: "grep", input: {}, content: [{ type: "text", text: "CLAVE" }] };
out.cancelled = await call("tool_call", tool, undefined);
out.no = await call("tool_call", tool, JSON.stringify({ allow: false, reason: "entera" }));
out.yes = (await call("tool_call", tool, JSON.stringify({ allow: true }))) ?? null;
out.unchecked = (await call("tool_result", grep, undefined)).content[0].text;
console.log(JSON.stringify(out));
`)
		type stopped struct {
			Block  bool
			Reason string
		}
		type said struct {
			Command, Description, Unchecked string
			Cancelled, No                   stopped
			Yes                             *stopped
		}
		run := func(own string) (got said) {
			t.Helper()
			cmd := exec.Command(node, filepath.Join(dir, "probar.mjs"))
			cmd.Env = append(os.Environ(), "NXY_WORDS="+own)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("%s: %v", out, err)
			}
			return got
		}
		for _, l := range both {
			own, err := json.Marshal(map[string]string{"denied": l.denied, "unchecked": l.unchecked, "asks": l.asks})
			if err != nil {
				t.Fatal(err)
			}
			want := said{Command: permissionsCommand, Description: l.asks, Unchecked: l.unchecked,
				Cancelled: stopped{true, l.denied}, No: stopped{true, "entera"}}
			if got := run(string(own)); got != want {
				t.Errorf("%s: %+v, want %+v", l.lang, got, want)
			}
		}
		// without its texts it blocks all the same, and says nothing
		want := said{Command: permissionsCommand, Cancelled: stopped{Block: true}, No: stopped{true, "entera"}}
		for _, own := range []string{"", "roto", "null", `{"denied":7}`} {
			if got := run(own); got != want {
				t.Errorf("NXY_WORDS=%q: %+v, want %+v", own, got, want)
			}
		}
	})
}

// TestBridgeNoticeOnce: the notice of the bridge is told once in each
// conversation, whatever the language it was saved in.
func TestBridgeNoticeOnce(t *testing.T) {
	// the Spanish one as it was saved before there were languages
	notices := map[string]string{
		"es": "Con una suscripción de Claude, este puente es sólo para uso propio; para otras personas hace falta una API key.",
		"en": "With a Claude subscription, this bridge is only for your own use; other people need an API key.",
	}
	// told are the notices of the bridge after going to it, away and back
	told := func(t *testing.T, lang string, had ...string) []string {
		c := open(t, Options{Words: words.New(lang), Env: []string{fakeModeVar + "=puente"}, Notices: had})
		for _, provider := range []string{"claude-bridge", "anthropic", "claude-bridge"} {
			if err := c.s.SetModel(provider, "opus"); err != nil {
				t.Fatal(err)
			}
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		var out []string
		for _, text := range c.told() {
			if text == notices["es"] || text == notices["en"] {
				out = append(out, text)
			}
		}
		return out
	}
	for _, lang := range []string{"es", "en"} {
		for _, saved := range []string{"es", "en"} {
			t.Run("saved in "+saved+", resumed in "+lang, func(t *testing.T) {
				if got := told(t, lang, "otro aviso", notices[saved]); len(got) != 0 {
					t.Errorf("told again: %q", got)
				}
			})
		}
		t.Run("without it, in "+lang, func(t *testing.T) {
			// one that only looks like it does not count
			if got := told(t, lang, "otro aviso", notices["es"]+" y más"); !slices.Equal(got, []string{notices[lang]}) {
				t.Errorf("told %q", got)
			}
		})
	}
}
