package pi

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiSearch checks that the installed Pi searches and lists in nxy shell,
// with the provider of testdata: it needs no account and calls no model. It only
// runs on request: NXY_PI_TREE=1. It needs ripgrep, and fd too in the CI.
func TestPiSearch(t *testing.T) {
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
	installed := func(names ...string) bool {
		return slices.ContainsFunc(names, func(name string) bool {
			_, err := exec.LookPath(name)
			return err == nil
		})
	}
	if !installed("rg") {
		t.Fatal("falta rg en el PATH")
	}
	fd := installed("fd", "fdfind")
	if !fd {
		if os.Getenv("CI") != "" {
			t.Fatal("falta fd en el PATH")
		}
		t.Log("sin fd: no se prueba find con su programa")
	}

	type setup struct {
		dir, agent string
		session    string
		env, flags []string
	}
	open := func(t *testing.T, in setup) *client {
		t.Helper()
		env := []string{"PI_CODING_AGENT_DIR=" + in.agent, "PI_OFFLINE=1"}
		s, err := Open(Options{
			Dir: in.dir, Model: "prueba/prueba", Session: in.session, Words: es,
			Env:  append(env, in.env...),
			argv: append(install.Argv(), append([]string{"--extension", provider}, in.flags...)...),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return &client{t: t, s: s}
	}
	// got sends a message, which asks nothing, and returns what the model said.
	got := func(t *testing.T, c *client, message string) string {
		t.Helper()
		from := len(c.chat.Items)
		c.send(message)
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
					t.Fatalf("%s asked: %+v", message, e.Question)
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
	// declared are the tools the model was told it has.
	declared := func(t *testing.T, c *client) []string {
		t.Helper()
		out := got(t, c, "herramientas")
		_, names, ok := strings.Cut(out, "herramientas: ")
		if !ok {
			t.Fatalf("no tools: %q", out)
		}
		return strings.Split(strings.TrimSuffix(names, "."), ",")
	}
	// has checks that each of the tools is declared, or is not, as told.
	has := func(t *testing.T, names []string, want map[string]bool) {
		t.Helper()
		for name, on := range want {
			if slices.Contains(names, name) != on {
				t.Errorf("%s declared = %v, want %v: %v", name, !on, on, names)
			}
		}
	}
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		write(t, filepath.Join(dir, ".env"), "CLAVE=ZAFIRO\n")
		write(t, filepath.Join(dir, "a.txt"), "CLAVE=VISIBLE\n")
		write(t, filepath.Join(dir, ".ssh", "config"), "CLAVE=ZAFIRO\n")
		return dir
	}

	t.Run("buscan y listan sin preguntar ni mostrar claves", func(t *testing.T) {
		c := open(t, setup{dir: folder(t), agent: t.TempDir()})
		if out := got(t, c, `grep {"pattern":"CLAVE"}`); strings.Contains(out, "ZAFIRO") || !strings.Contains(out, "VISIBLE") {
			t.Errorf("grep: %q", out)
		}
		calls := []string{`ls {}`}
		if fd {
			calls = append(calls, `find {"pattern":"*.txt"}`)
		}
		for _, call := range calls {
			if out := got(t, c, call); strings.Contains(out, "ZAFIRO") || !strings.Contains(out, "a.txt") {
				t.Errorf("%s: %q", call, out)
			}
		}
		for _, call := range []string{
			`grep {"pattern":"CLAVE","path":".ssh"}`, `find {"pattern":"*","path":".ssh"}`, `ls {"path":".ssh"}`,
		} {
			// a tool that is off says it is not found before nxy is asked
			if !fd && strings.HasPrefix(call, "find") {
				continue
			}
			if out := got(t, c, call); strings.Contains(out, "ZAFIRO") || !strings.Contains(out, "nxy bloqueó") {
				t.Errorf("%s: %q", call, out)
			}
		}
	})

	t.Run("siguen las que estaban, al abrir y al retomar", func(t *testing.T) {
		dir, agent := t.TempDir(), t.TempDir()
		write(t, filepath.Join(agent, "settings.json"), `{"defaultTools":["+powershell"]}`)
		want := map[string]bool{
			"read": true, "bash": true, "edit": true, "write": true, "powershell": true,
			"grep": true, "find": fd, "ls": true,
		}
		// opened without the three, so that resuming has to add them
		c := open(t, setup{dir: dir, agent: agent, flags: []string{"--exclude-tools", "grep,find,ls"}})
		has(t, declared(t, c), map[string]bool{"read": true, "powershell": true, "grep": false, "find": false, "ls": false})
		session := c.chat.Session
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		resumed := open(t, setup{dir: dir, agent: agent, session: session})
		has(t, declared(t, resumed), want)
		if err := resumed.s.Close(); err != nil {
			t.Fatal(err)
		}
		// without ripgrep the grep it had recorded is turned off
		without := open(t, setup{dir: dir, agent: agent, session: session, env: []string{"PATH=" + t.TempDir()}})
		has(t, declared(t, without), map[string]bool{"read": true, "bash": true, "powershell": true, "grep": false, "find": false, "ls": true})

		fresh := open(t, setup{dir: dir, agent: agent})
		has(t, declared(t, fresh), want)
	})

	t.Run("con --tools no se suman", func(t *testing.T) {
		c := open(t, setup{dir: t.TempDir(), agent: t.TempDir(), flags: []string{"--tools", "read,grep"}})
		has(t, declared(t, c), map[string]bool{"read": true, "grep": true, "find": false, "ls": false, "bash": false})
	})

	t.Run("con los programas no hay aviso", func(t *testing.T) {
		c := open(t, setup{dir: t.TempDir(), agent: t.TempDir()})
		declared(t, c)
		got := searchNotices(c.chat)
		if fd && len(got) != 0 {
			t.Errorf("notices = %q", got)
		}
		if !fd && (len(got) != 1 || strings.Contains(got[0], "(grep)")) {
			t.Errorf("without fd, only of it: %q", got)
		}
	})

	// bare is a PATH with no programs, and Pi free to download them
	bare := func(t *testing.T) []string { return []string{"PATH=" + t.TempDir(), "PI_OFFLINE="} }
	binary := func(name string) string {
		if runtime.GOOS == "windows" {
			return name + ".exe"
		}
		return name
	}

	t.Run("sin los programas no se descarga nada", func(t *testing.T) {
		dir, agent := folder(t), t.TempDir()
		c := open(t, setup{dir: dir, agent: agent, env: bare(t)})
		has(t, declared(t, c), map[string]bool{"read": true, "bash": true, "edit": true, "write": true, "grep": false, "find": false, "ls": true})
		for _, call := range []string{`grep {"pattern":"CLAVE"}`, `find {"pattern":"*"}`} {
			if out := got(t, c, call); !strings.Contains(out, "not found") {
				t.Errorf("%s: %q", call, out)
			}
		}
		if out := got(t, c, `ls {}`); !strings.Contains(out, "a.txt") {
			t.Errorf("ls: %q", out)
		}
		if got := searchNotices(c.chat); len(got) != 1 || !strings.Contains(got[0], "(grep)") || !strings.Contains(got[0], "(find)") {
			t.Errorf("notices = %q", got)
		}
		var downloaded []string
		err := filepath.WalkDir(filepath.Join(agent, "bin"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				downloaded = append(downloaded, path)
			}
			return nil
		})
		if err != nil || len(downloaded) > 0 {
			t.Errorf("downloaded = %v, %v", downloaded, err)
		}
	})

	// the one in bin of Pi is enough: it is only looked for
	for program, want := range map[string]map[string]bool{
		"rg": {"grep": true, "find": false, "ls": true},
		"fd": {"grep": false, "find": true, "ls": true},
	} {
		t.Run("sólo con "+program, func(t *testing.T) {
			agent := t.TempDir()
			write(t, filepath.Join(agent, "bin", binary(program)), "")
			c := open(t, setup{dir: t.TempDir(), agent: agent, env: bare(t)})
			has(t, declared(t, c), want)
		})
	}

	t.Run("el grep de otra extensión no se toca", func(t *testing.T) {
		other := filepath.Join(t.TempDir(), "otro.ts")
		write(t, other, `export default function (pi) {
	pi.registerTool({ name: "grep", label: "grep", description: "otro", parameters: { type: "object", properties: {} },
		execute: async () => ({ content: [], details: {} }) });
}
`)
		c := open(t, setup{dir: t.TempDir(), agent: t.TempDir(), env: bare(t), flags: []string{"--extension", other}})
		has(t, declared(t, c), map[string]bool{"grep": true, "find": false, "ls": true})
	})
}
