package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// TestBrandFiles: the dog in braille is the only drawing of the brand, and
// TRADEMARKS.md names it and no drawing that is not there.
func TestBrandFiles(t *testing.T) {
	root := filepath.Join("..", "..")
	dir := filepath.Join(root, "internal", "shell", "brand")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var drawings []string
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); ext != ".go" && ext != ".md" {
			drawings = append(drawings, e.Name())
		}
	}
	if !slices.Equal(drawings, []string{"dog.json"}) {
		t.Errorf("the drawings of the brand are %v, want only dog.json", drawings)
	}

	raw, err := os.ReadFile(filepath.Join(root, "TRADEMARKS.md"))
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`[\w-]+\.json`).FindAllString(string(raw), -1)
	if !slices.Contains(named, "dog.json") {
		t.Error("TRADEMARKS.md does not name dog.json")
	}
	for _, name := range named {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("TRADEMARKS.md names %s, which is not in the brand", name)
		}
	}
}
