package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// CLAUDE_PROJECT_DIR belongs to the host: one production file reads it, the rest ask that one.
func TestProjectDirEnvOneReader(t *testing.T) {
	root := filepath.Join("..", "..")
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && s == "CLAUDE_PROJECT_DIR" {
					found = true
				}
			}
			return !found
		})
		if found {
			files = append(files, filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Errorf("the literal CLAUDE_PROJECT_DIR must be in exactly one non-test .go file, found in %d: %v", len(files), files)
	}
}

// The slash command and agent prefixes belong to the host: internal/app gets them from HostNames.
// The same goes for the host's event and tool names, which internal/design may not say either.
// internal/filter may not spell a slash command.
func TestAppHasNoHostLiterals(t *testing.T) {
	prefixed := regexp.MustCompile(`nxy:[A-Za-z]|^/?nxy:$`)
	hostNames := regexp.MustCompile(`AskUserQuestion|SubagentStop|\bStop\b`)
	fset := token.NewFileSet()
	for _, pkg := range []string{"app", "design", "filter"} {
		files, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in internal/%s: %v", pkg, err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, err := strconv.Unquote(lit.Value)
					if err == nil && (pkg != "filter" && hostNames.MatchString(s) ||
						pkg == "app" && prefixed.MatchString(s) || strings.Contains(s, "/nxy:")) {
						t.Errorf("%s: host literal %s", fset.Position(lit.Pos()), lit.Value)
					}
				}
				return true
			})
		}
	}
	// The embedded prompts are part of internal/design too.
	prompts, err := filepath.Glob(filepath.Join("..", "design", "prompts", "*.md"))
	if err != nil || len(prompts) == 0 {
		t.Fatalf("no prompts in internal/design: %v", err)
	}
	for _, path := range prompts {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if m := hostNames.FindString(string(b)); m != "" {
			t.Errorf("%s: host literal %q", path, m)
		}
	}
}
