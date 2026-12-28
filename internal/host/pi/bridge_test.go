package pi

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// bridgeWorld is a folder of nxy and one of the Pi of the person, both empty,
// without claude in PATH.
type bridgeWorld struct{ home, agent string }

func newBridgeWorld(t *testing.T) bridgeWorld {
	t.Helper()
	w := bridgeWorld{home: t.TempDir(), agent: t.TempDir()}
	t.Setenv("NXY_HOME", w.home)
	t.Setenv("PI_CODING_AGENT_DIR", w.agent)
	noClaude(t)
	return w
}

// plantBridge installs in folder a bridge with its copy of claude, the fake one,
// and returns its entry and its claude.
func plantBridge(t *testing.T, folder string) (entry, claude string) {
	t.Helper()
	pkg := filepath.Join(folder, "node_modules", "pi-claude-bridge")
	entry = filepath.Join(pkg, "src", "index.ts")
	writeFile(t, filepath.Join(pkg, "package.json"), `{"name":"pi-claude-bridge","version":"0.13.4"}`)
	writeFile(t, entry, "export default () => {}\n")

	system := map[string]string{"windows": "win32"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	arch := map[string]string{"amd64": "x64"}[runtime.GOARCH]
	if arch == "" {
		arch = runtime.GOARCH
	}
	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	claude = filepath.Join(folder, "node_modules", "@anthropic-ai", "claude-agent-sdk-"+system+"-"+arch, name)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, claude, string(binary))
	if err := os.Chmod(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	return entry, claude
}

func (w bridgeWorld) own(t *testing.T) (entry, claude string) {
	t.Helper()
	return plantBridge(t, filepath.Join(w.home, "shell", "tools", "claude-bridge", "0.13.4"))
}

// tree is every file of dir with what it says.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// extensions are those given to a launch besides the one of permissions.
func extensions(argv []string) []string {
	var out []string
	for i, a := range argv {
		if a == "--extension" && i+1 < len(argv) {
			out = append(out, argv[i+1])
		}
	}
	return out
}

func signsInWith(t *testing.T, claude string) {
	t.Helper()
	spec, err := LoginProgram("claude-bridge", chat.LoginBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(spec.Argv, []string{claude, "auth", "login"}) {
		t.Errorf("argv = %q, want the claude %s", spec.Argv, claude)
	}
}

func listed(t *testing.T, s *Session) []chat.Provider {
	t.Helper()
	got, err := s.Providers("")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func bridgeOf(got []chat.Provider) *chat.Provider {
	if i := slices.IndexFunc(got, func(p chat.Provider) bool { return p.ID == "claude-bridge" }); i >= 0 {
		return &got[i]
	}
	return nil
}

func TestBridge(t *testing.T) {
	t.Run("the copy of nxy", func(t *testing.T) {
		w := newBridgeWorld(t)
		writeFile(t, filepath.Join(w.agent, "settings.json"), `{"packages":["npm:otro"]}`)
		before := tree(t, w.agent)
		entry, claude := w.own(t)

		signsInWith(t, claude)
		t.Setenv(fakeClaudeVar, "fuera")
		c := open(t, Options{})
		if p := bridgeOf(listed(t, c.s)); p == nil || p.Ready || p.Install {
			t.Errorf("claude-bridge = %+v, want signed out as its claude says", p)
		}
		if got := extensions(c.launches()[0]); !reflect.DeepEqual(got, []string{entry}) {
			t.Errorf("extensions = %q, want %q", got, entry)
		}
		if got := tree(t, w.agent); !reflect.DeepEqual(got, before) {
			t.Errorf("the folder of Pi changed: %v", got)
		}
	})

	for name, settings := range map[string]string{
		"the one of the person":            `{"packages":["npm:pi-claude-bridge"]}`,
		"the one of the person, as object": `{"packages":[{"source":"npm:pi-claude-bridge@0.13.4"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newBridgeWorld(t)
			writeFile(t, filepath.Join(w.agent, "settings.json"), settings)
			_, claude := plantBridge(t, filepath.Join(w.agent, "npm"))
			w.own(t)

			signsInWith(t, claude)
			c := open(t, Options{})
			if err := c.s.Ready(); err != nil {
				t.Fatal(err)
			}
			if got := extensions(c.launches()[0]); len(got) != 0 {
				t.Errorf("loaded twice: %q", got)
			}
		})
	}

	t.Run("without any, it is said to be missing", func(t *testing.T) {
		newBridgeWorld(t)
		c := open(t, Options{Env: []string{fakeModeVar + "=sin puente"}})
		got := listed(t, c.s)
		want := chat.Provider{ID: "claude-bridge", Name: "Claude", Ways: []chat.LoginWay{chat.LoginBrowser}, Install: true}
		if len(got) == 0 || !reflect.DeepEqual(got[len(got)-1], want) {
			t.Errorf("providers = %+v, want the last to be %+v", got, want)
		}
		_, err := LoginProgram("claude-bridge", chat.LoginBrowser)
		if !errors.Is(err, ErrNoProgram) {
			t.Fatalf("err = %v", err)
		}
		for _, l := range []*words.Words{es, words.New("en")} {
			got := l.Error(err)
			if !strings.Contains(got, "nxy shell --check") || strings.Contains(got, "claude-code") || strings.Contains(got, "Claude Code") {
				t.Errorf("%s: %q", l.Lang(), got)
			}
		}
		if got := extensions(c.launches()[0]); len(got) != 0 {
			t.Errorf("extensions = %q", got)
		}
	})

	t.Run("installed, it is not said to be missing", func(t *testing.T) {
		w := newBridgeWorld(t)
		w.own(t)
		c := open(t, Options{Env: []string{fakeModeVar + "=sin puente"}})
		if p := bridgeOf(listed(t, c.s)); p != nil {
			t.Errorf("claude-bridge = %+v", p)
		}
	})

	// quiet checks that nothing of a crash was told.
	quiet := func(t *testing.T, c *client) {
		t.Helper()
		for _, e := range c.events {
			if e.Type == chat.Notice && e.Level == "error" || e.Type == chat.TurnEnded && e.Result != chat.Done {
				t.Errorf("event = %+v", e)
			}
		}
	}

	t.Run("restart without messages", func(t *testing.T) {
		w := newBridgeWorld(t)
		c := open(t, Options{})
		if err := c.s.Ready(); err != nil {
			t.Fatal(err)
		}
		entry, _ := w.own(t)
		if err := c.s.Restart(); err != nil {
			t.Fatal(err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		quiet(t, c)
		launches := c.launches()
		if len(launches) != 2 {
			t.Fatalf("launches = %q", launches)
		}
		if got := extensions(launches[1]); !reflect.DeepEqual(got, []string{entry}) {
			t.Errorf("extensions = %q, want %q", got, entry)
		}
	})

	t.Run("restart with messages", func(t *testing.T) {
		newBridgeWorld(t)
		c := open(t, Options{Model: "anthropic/sonnet", Effort: "low", Mode: chat.ModeYolo})
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if err := c.s.Restart(); err != nil {
			t.Fatal(err)
		}
		c.send("otra")
		c.until(ofType(chat.TurnEnded))
		quiet(t, c)
		launches := c.launches()
		if len(launches) != 2 || !slices.Contains(launches[1], "/sesiones/uno.jsonl") {
			t.Fatalf("launches = %q", launches)
		}
		models, levels := 0, 0
		for _, e := range c.received() {
			if e.Type == "set_model" && e.ModelID == "sonnet" {
				models++
			}
			if e.Type == "set_thinking_level" && e.Level == "low" {
				levels++
			}
		}
		if models != 2 || levels != 2 {
			t.Errorf("model set %d times and effort %d", models, levels)
		}
		if n := c.count(chat.Session); n != 1 {
			t.Errorf("sessions told = %d", n)
		}
	})

	t.Run("no restart with a turn going on", func(t *testing.T) {
		newBridgeWorld(t)
		c := open(t, Options{})
		c.send("largo")
		if err := c.s.Restart(); err == nil {
			t.Fatal("restarted in the middle of a turn")
		}
		c.send("seguí")
		c.until(ofType(chat.TurnEnded))
		if n := len(c.launches()); n != 1 {
			t.Errorf("launches = %d", n)
		}
	})

	t.Run("a closed one does not restart", func(t *testing.T) {
		newBridgeWorld(t)
		c := open(t, Options{})
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Restart(); !errors.Is(err, ErrClosed) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("the claude of each system", func(t *testing.T) {
		addon, ok := AddonOf("claude-bridge")
		if !ok || addon.Version != "0.13.4" || addon.Name != "pi-claude-bridge" || addon.Size <= 0 ||
			!strings.Contains(addon.ByHand, "pi-claude-bridge@0.13.4") {
			t.Fatalf("addon = %+v, %v", addon, ok)
		}
		for _, c := range []struct {
			goos, goarch string
			musl         bool
			want         string
		}{
			{"windows", "amd64", false, "claude-agent-sdk-win32-x64/claude.exe"},
			{"darwin", "arm64", false, "claude-agent-sdk-darwin-arm64/claude"},
			{"linux", "amd64", false, "claude-agent-sdk-linux-x64/claude"},
			{"linux", "arm64", true, "claude-agent-sdk-linux-arm64-musl/claude"},
		} {
			if got := claudeBinaries(c.goos, c.goarch, c.musl)[0]; got != "@anthropic-ai/"+c.want {
				t.Errorf("%s %s %v: %s", c.goos, c.goarch, c.musl, got)
			}
		}
	})
}
