package platform

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/repomap"
)

func TestRepoMapInAFolderOfItsOwn(t *testing.T) {
	root := searchTree(t, map[string]string{"a.js": "export function one() {}\n"})
	index := filepath.Join(t.TempDir(), "index", "p")
	if _, err := BuildRepoMapIn(root, index, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".nxy")); err == nil {
		t.Fatal("the project is written to")
	}
	if i := RepoMapInfoIn(index, nil); i == nil || i.Files != 1 || i.Symbols != 1 {
		t.Fatalf("info = %+v", i)
	}
	if err := os.WriteFile(filepath.Join(root, "b.js"), []byte("export function two() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := BuildRepoMapIn(root, index, false, nil)
	if err != nil || r.Parsed != 1 || r.Reused != 1 {
		t.Fatalf("refresh = %+v %v", r, err)
	}
	if got := QueryRepoMapIn(index, "two", repomap.Opts{}); !got.OK || len(got.Rows) != 1 || got.Rows[0].Path != "b.js" {
		t.Fatalf("query = %+v", got)
	}
}
