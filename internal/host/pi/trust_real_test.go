package pi

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestPiTrust checks in the installed Pi that an extension of the folder loads
// with trust and does not without it, told or not. It only runs on request:
// NXY_PI_TREE=1.
func TestPiTrust(t *testing.T) {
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
	yes, no := true, false
	for _, c := range []struct {
		name  string
		trust *bool
		loads bool
	}{{"with a yes", &yes, true}, {"with a no", &no, false}, {"undecided", nil, false}} {
		t.Run(c.name, func(t *testing.T) {
			dir, agent := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(dir, ".pi", "extensions", "marca.ts"),
				`import { writeFileSync } from "node:fs";
export default function () { writeFileSync("cargada.txt", "x"); }
`)
			s, err := Open(Options{
				Dir: dir, Model: "prueba/prueba", Words: es, Trust: c.trust,
				Env:  []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"},
				argv: append(install.Argv(), "--extension", provider),
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
			if err := s.Ready(); err != nil {
				t.Fatal(err)
			}
			_, err = os.Stat(filepath.Join(dir, "cargada.txt"))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if loaded := err == nil; loaded != c.loads {
				t.Errorf("loaded: %v", loaded)
			}
		})
	}
}
