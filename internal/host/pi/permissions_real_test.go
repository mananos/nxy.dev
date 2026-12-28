package pi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiPermissions checks the extension of permissions in the installed Pi,
// with the provider of testdata: it needs no account and calls no model. It only
// runs on request: NXY_PI_TREE=1.
func TestPiPermissions(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := filepath.Abs(filepath.Join("testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	mode := chat.ModeManual // of the next one that is started
	start := func(t *testing.T, extension []byte, flags ...string) (*client, string) {
		t.Helper()
		dir, agent := t.TempDir(), t.TempDir()
		s, err := Open(Options{
			Dir: dir, Model: "prueba/prueba", Words: es, Mode: mode,
			Env:       []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
			argv:      append(install.Argv(), append([]string{"--extension", provider}, flags...)...),
			extension: extension,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return &client{t: t, s: s}, dir
	}
	// run asks the model for a write, answers the permission and returns what
	// the model got back.
	run := func(t *testing.T, c *client, a chat.Answer) string {
		t.Helper()
		c.send(`write {"path":"marca.txt","content":"hecho"}`)
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				switch e.Type {
				case chat.Question:
					if e.Question.Kind != chat.AskPermission || e.Question.Title != "write" {
						t.Fatalf("question = %+v", e.Question)
					}
					c.answer(e.ID, a)
				case chat.TurnEnded:
					if c.count(chat.Question) != 1 {
						t.Fatalf("questions = %d: %+v", c.count(chat.Question), c.events)
					}
					return strings.Join(texts(c.chat), "\n")
				}
			case <-timeout:
				t.Fatalf("the turn did not end: %+v", c.events)
			}
		}
	}
	yes, no := true, false

	t.Run("negada no toca el disco", func(t *testing.T) {
		c, dir := start(t, nil)
		got := run(t, c, chat.Answer{Confirmed: &no, Value: "porque ZAFIRO"})
		if _, err := os.Stat(filepath.Join(dir, "marca.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the tool ran: %v", err)
		}
		if !strings.Contains(got, "porque ZAFIRO") {
			t.Errorf("the model did not get the reason: %q", got)
		}
	})

	t.Run("permitida sí", func(t *testing.T) {
		c, dir := start(t, nil)
		got := run(t, c, chat.Answer{Confirmed: &yes})
		if b, err := os.ReadFile(filepath.Join(dir, "marca.txt")); err != nil || string(b) != "hecho" {
			t.Errorf("the tool did not run: %q, %v; %q", b, err, got)
		}
	})

	t.Run("en Yolo una edición corre y un push forzado queda bloqueado", func(t *testing.T) {
		mode = chat.ModeYolo
		defer func() { mode = chat.ModeManual }()
		c, dir := start(t, nil)
		// said runs one call, which asks nothing, and returns the whole chat
		said := func(call string) string {
			t.Helper()
			c.send(call)
			timeout := time.After(treeWait)
			for {
				select {
				case e, ok := <-c.s.Events():
					if !ok {
						t.Fatalf("events closed: %+v", c.events)
					}
					c.events = append(c.events, e)
					c.chat.Apply(e)
					switch e.Type {
					case chat.Question:
						t.Fatalf("%s asked: %+v", call, e.Question)
					case chat.TurnEnded:
						return strings.Join(texts(c.chat), "\n")
					}
				case <-timeout:
					t.Fatalf("the turn did not end: %+v", c.events)
				}
			}
		}
		said(`write {"path":"marca.txt","content":"hecho"}`)
		if b, err := os.ReadFile(filepath.Join(dir, "marca.txt")); err != nil || string(b) != "hecho" {
			t.Errorf("the tool did not run: %q, %v", b, err)
		}
		if out := said(`bash {"command":"git push --force"}`); !strings.Contains(out, "terminal") {
			t.Errorf("forced push: %q", out)
		}
	})

	t.Run("los archivos con claves no se leen", func(t *testing.T) {
		// without --tools, as the shell opens it
		c, dir := start(t, nil)
		for name, content := range map[string]string{
			".env": "CLAVE=ZAFIRO\n", ".env.example": "CLAVE=PLANTILLA\n", "a.txt": "CLAVE=VISIBLE\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		calls := []string{`read {"path":".env"}`, `read {"path":"@.env"}`}
		// Windows only lets some users link; the runners of the CI can
		if err := os.Symlink(".env", filepath.Join(dir, "enlace")); err == nil {
			calls = append(calls, `read {"path":"enlace"}`)
		} else if os.Getenv("CI") != "" {
			t.Fatal(err)
		} else {
			t.Log("sin probar el enlace:", err)
		}
		// got runs one call, which asks nothing, and returns what the model got
		got := func(call string) string {
			t.Helper()
			from := len(c.chat.Items)
			c.send(call)
			timeout := time.After(treeWait)
			for {
				select {
				case e, ok := <-c.s.Events():
					if !ok {
						t.Fatalf("events closed: %+v", c.events)
					}
					c.events = append(c.events, e)
					c.chat.Apply(e)
					switch e.Type {
					case chat.Question:
						t.Fatalf("%s asked: %+v", call, e.Question)
					case chat.TurnEnded:
						var out []string
						for _, it := range c.chat.Items[from:] {
							if it.Kind == chat.KindText {
								out = append(out, it.Text)
							}
						}
						return strings.Join(out, "\n")
					}
				case <-timeout:
					t.Fatalf("the turn did not end: %+v", c.events)
				}
			}
		}
		for _, call := range calls {
			if out := got(call); strings.Contains(out, "ZAFIRO") || !strings.Contains(out, "claves") {
				t.Errorf("%s: %q", call, out)
			}
		}
		if out := got(`grep {"pattern":"CLAVE"}`); strings.Contains(out, "ZAFIRO") ||
			!strings.Contains(out, "VISIBLE") || !strings.Contains(out, "ocultó") {
			t.Errorf("grep: %q", out)
		}
		if out := got(`read {"path":".env.example"}`); !strings.Contains(out, "PLANTILLA") {
			t.Errorf(".env.example: %q", out)
		}
	})

	for name, source := range map[string]string{
		"que no compila":       "esto no es (",
		"que no registra nada": "export default function () {}\n",
	} {
		t.Run("extensión "+name+" no abre", func(t *testing.T) {
			c, _ := start(t, []byte(source))
			if err := c.s.Ready(); !errors.Is(err, ErrNoPermissions) {
				t.Fatalf("Ready = %v", err)
			}
		})
	}
}
