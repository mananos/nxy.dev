package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func searchTree(t *testing.T, tree map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, text := range tree {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestTextSearch(t *testing.T) {
	root := searchTree(t, map[string]string{
		".gitignore":        "gen/\n",
		"a.go":              "  cancel(x)\r\nCancel(y)\ncancelAll()\ncancel()\ncancel()\n",
		"sub/b.go":          "// " + strings.Repeat("z", 300) + " cancel\n",
		"gen/c.go":          "cancel()\n",
		"node_modules/d.js": "cancel()\n",
		"bin.go":            "cancel\x00\n",
		".env":              "cancel=1\n",
		"e.go":              "f(a.b)\nf(axb)\n",
	})
	at := func(r TextResult) []string {
		var out []string
		for _, row := range r.Rows {
			out = append(out, fmt.Sprintf("%s:%d", row.Path, row.Line))
		}
		return out
	}
	ctx := context.Background()

	r := TextSearch(ctx, root, "cancel", TextOpts{})
	if want := []string{"a.go:1", "a.go:2", "a.go:3", "sub/b.go:1"}; !r.OK || r.Truncated || !slices.Equal(at(r), want) {
		t.Fatalf("rows = %v, want %v (3 per file, what rg skips is skipped)", at(r), want)
	}
	if r.Rows[0].Text != "cancel(x)" || len(r.Rows[3].Text) != 200 {
		t.Errorf("trim and cap: %q %d", r.Rows[0].Text, len(r.Rows[3].Text))
	}
	if got, want := at(TextSearch(ctx, root, "Cancel", TextOpts{})), []string{"a.go:2"}; !slices.Equal(got, want) {
		t.Errorf("a capital makes it exact: %v", got)
	}
	if got, want := at(TextSearch(ctx, root, "cancel", TextOpts{Word: true, MaxPerFile: 9})), []string{"a.go:1", "a.go:2", "a.go:4", "a.go:5", "sub/b.go:1"}; !slices.Equal(got, want) {
		t.Errorf("word: %v", got)
	}
	if got, want := at(TextSearch(ctx, root, "a.b", TextOpts{})), []string{"e.go:1"}; !slices.Equal(got, want) {
		t.Errorf("literal: %v", got)
	}
	if r := TextSearch(ctx, root, "cancel", TextOpts{MaxRows: 2}); len(r.Rows) != 2 || !r.Truncated {
		t.Errorf("row cap: %+v", r)
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if r := TextSearch(done, root, "cancel", TextOpts{}); r.OK || r.Reason == "" {
		t.Errorf("cancelled: %+v", r)
	}
}
