package pi

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiLogin checks in the installed Pi, with no network nor account, the list
// of providers, that a credential written outside is taken by refreshing its
// provider, and the options of pi auth login nxy uses. It only runs on request:
// NXY_PI_TREE=1.
func TestPiLogin(t *testing.T) {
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

	t.Run("the options of pi auth", func(t *testing.T) {
		argv := append(install.Argv(), "auth", "--help")
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env = append(os.Environ(), "PI_CODING_AGENT_DIR="+t.TempDir(), "PI_OFFLINE=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "auth login <provider> [--api-key] [--no-browser]") {
			t.Errorf("auth --help = %v\n%s", err, out)
		}
	})

	t.Run("the list and a new credential", func(t *testing.T) {
		agent := t.TempDir()
		s, err := Open(Options{
			Dir: t.TempDir(),
			Env: []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1", "MISTRAL_API_KEY="},
			// its providers are of an extension: only the one of nxy is listed
			argv: append(install.Argv(), "--extension", provider),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed

		find := func(list []chat.Provider, id string) *chat.Provider {
			if i := slices.IndexFunc(list, func(p chat.Provider) bool { return p.ID == id }); i >= 0 {
				return &list[i]
			}
			return nil
		}
		has := func() bool {
			t.Helper()
			models, err := s.Models()
			if err != nil {
				t.Fatal(err)
			}
			return slices.ContainsFunc(models, func(m chat.ModelInfo) bool { return m.Provider == "mistral" })
		}

		list, err := s.Providers("")
		if err != nil {
			t.Fatal(err)
		}
		if p := find(list, "mistral"); p == nil || p.Ready || p.Name == "" || !slices.Equal(p.Ways, []chat.LoginWay{chat.LoginKey}) {
			t.Fatalf("mistral = %+v", p)
		}
		if p := find(list, "anthropic"); p == nil || !slices.Equal(p.Ways, []chat.LoginWay{chat.LoginBrowser, chat.LoginNoBrowser, chat.LoginKey}) {
			t.Errorf("anthropic = %+v", p)
		}
		if p := find(list, "claude-bridge"); p == nil || p.Name != "Claude" || !slices.Equal(p.Ways, []chat.LoginWay{chat.LoginBrowser, chat.LoginNoBrowser}) {
			t.Errorf("claude-bridge = %+v", p)
		}
		if p := find(list, "prueba"); p != nil {
			t.Errorf("of an extension: %+v", p)
		}
		if has() {
			t.Fatal("mistral has models before the credential")
		}

		credential := `{"mistral":{"type":"api_key","key":"falsa"}}`
		if err := os.WriteFile(filepath.Join(agent, "auth.json"), []byte(credential), 0o600); err != nil {
			t.Fatal(err)
		}
		list, err = s.Providers("mistral")
		if err != nil {
			t.Fatal(err)
		}
		if p := find(list, "mistral"); p == nil || !p.Ready {
			t.Errorf("mistral = %+v", p)
		}
		if !has() {
			t.Error("mistral has no models after the credential")
		}
	})
}
