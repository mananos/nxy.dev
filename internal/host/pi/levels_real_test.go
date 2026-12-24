package pi

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestPiLevels checks that the levels told of the model in use are the ones the
// installed Pi gives for it. It only runs on request: NXY_PI_TREE=1.
func TestPiLevels(t *testing.T) {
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
	s, err := Open(Options{
		Dir: t.TempDir(), Model: "prueba/prueba",
		Env:  []string{"PI_CODING_AGENT_DIR=" + t.TempDir(), "PI_OFFLINE=1"},
		argv: append(install.Argv(), "--extension", provider),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
	if err := s.Ready(); err != nil {
		t.Fatal(err)
	}
	models, err := s.Models()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(models, func(m chat.ModelInfo) bool { return m.Provider == "prueba" && m.ID == "prueba" })
	if i < 0 {
		t.Fatalf("models = %+v", models)
	}
	levels, err := s.Efforts()
	if err != nil || !reflect.DeepEqual(models[i].Efforts, levels) {
		t.Errorf("told %q, Pi gives %q, %v", models[i].Efforts, levels, err)
	}
}
