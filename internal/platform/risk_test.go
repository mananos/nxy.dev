package platform

import (
	"path/filepath"
	"testing"
)

func TestLoadRiskPaths(t *testing.T) {
	home, project := setup(t)
	m := LoadRiskPaths(project, noEnv)
	if m["go.mod"] != 5 || m["**/migrations/**"] != 1 || m["**/auth/**"] != 2 || m[".github/**"] != 5 {
		t.Fatalf("defaults: %v", m)
	}
	writeFile(t, filepath.Join(home, "config.json"), `{"route":{"riskPaths":{"billing/**":1,"bad":"x","zero":0,"seven":7,"frac":2.5}}}`)
	writeFile(t, filepath.Join(project, ".nxy", "config.json"), `{"route":{"riskPaths":{"go.sum":0,"extra/**":3}}}`)
	m = LoadRiskPaths(project, noEnv)
	if m["billing/**"] != 1 || m["extra/**"] != 3 || m["go.mod"] != 5 {
		t.Fatalf("layered: %v", m)
	}
	for _, k := range []string{"go.sum", "bad", "zero", "seven", "frac"} {
		if _, ok := m[k]; ok {
			t.Fatalf("%q must stay out: %v", k, m)
		}
	}
}
