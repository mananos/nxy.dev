package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	// maxLines is the longest a function of the shell may be, from its func to
	// its closing brace.
	maxLines = 80
	// maxFields is the most fields a type of the shell may have.
	maxFields = 30
)

// sizedDirs are the folders of the shell held to the caps, with what hangs from
// them.
var sizedDirs = []string{"internal/app/shell", "internal/shell"}

// sizeException is a function or a type that is over its cap on purpose: the
// most it may measure and why.
type sizeException struct {
	max int
	why string
}

// sizeExceptions are named as folder.Function, folder.Type or folder.Type.Method.
// One that no longer passes the cap is to be removed, and none may grow.
var sizeExceptions = map[string]sizeException{
	"internal/app/shell.Config":  {32, "only data: what the shell is given to start"},
	"internal/shell/render.View": {32, "only data: what a frame shows"},
	"internal/shell/syntax.Line": {96, "one walk of a line, letter by letter"},
}

// size is what a function measures in lines or a type in fields.
type size struct{ n, max int }

func (s size) unit() string {
	if s.max == maxFields {
		return "fields"
	}
	return "lines"
}

// measure adds to into the functions and types of a file of a folder. Of those
// that are written once for each system, the largest counts.
func measure(dir, src string, into map[string]size) error {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return err
	}
	add := func(name string, s size) {
		key := dir + "." + name
		s.n = max(s.n, into[key].n)
		into[key] = s
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			name := n.Name.Name
			if n.Recv != nil {
				name = receiver(n.Recv.List[0].Type) + "." + name
			}
			add(name, size{fset.Position(n.End()).Line - fset.Position(n.Pos()).Line + 1, maxLines})
		case *ast.TypeSpec:
			if st, ok := n.Type.(*ast.StructType); ok {
				fields := 0
				for _, field := range st.Fields.List {
					fields += max(len(field.Names), 1) // an embedded one has no name
				}
				add(n.Name.Name, size{fields, maxFields})
			}
		}
		return true
	})
	return nil
}

// receiver is the name of the type of a method.
func receiver(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return receiver(e.X)
	case *ast.IndexExpr:
		return receiver(e.X)
	case *ast.IndexListExpr:
		return receiver(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

// sizeProblems are what passes its cap without an exception, what grew past its
// exception and the exceptions that are left over.
func sizeProblems(sizes map[string]size, exceptions map[string]sizeException) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(sizes)) {
		s := sizes[name]
		e, excepted := exceptions[name]
		switch {
		case s.n <= s.max:
		case !excepted:
			problems = append(problems, fmt.Sprintf("%s: %d %s, the cap is %d", name, s.n, s.unit(), s.max))
		case s.n > e.max:
			problems = append(problems, fmt.Sprintf("%s: %d %s, its exception allows %d", name, s.n, s.unit(), e.max))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(exceptions)) {
		if s, ok := sizes[name]; !ok || s.n <= s.max {
			problems = append(problems, name+": its exception is left over")
		}
		if exceptions[name].why == "" {
			problems = append(problems, name+": its exception does not say why")
		}
	}
	return problems
}

func TestShellSize(t *testing.T) {
	root := filepath.Join("..", "..")
	sizes := map[string]size{}
	for _, dir := range sizedDirs {
		files := 0
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			folder, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			files++
			return measure(filepath.ToSlash(folder), string(src), sizes)
		})
		if err != nil || files == 0 {
			t.Fatalf("no files in %s: %v", dir, err)
		}
	}
	for _, p := range sizeProblems(sizes, sizeExceptions) {
		t.Error(p)
	}

	// a sample with one of each, over and at the cap
	body := func(lines int) string { return "{\n" + strings.Repeat("_ = 0\n", lines-2) + "}\n" }
	fields := func(n int) string {
		var b strings.Builder
		for i := range n - 1 {
			fmt.Fprintf(&b, "f%d, ", i)
		}
		return "struct {\n" + b.String() + "last int\nembedded\n}\n"
	}
	sample := map[string]size{}
	src := "package p\n// a doc does not count\nfunc long() " + body(maxLines+1) +
		"func fits() " + body(maxLines) +
		"func (r *T[E]) method() " + body(maxLines+2) +
		"type big " + fields(maxFields) +
		"type full " + fields(maxFields-1)
	if err := measure("d", src, sample); err != nil {
		t.Fatal(err)
	}
	got := sizeProblems(sample, nil)
	want := []string{
		"d.T.method: 82 lines, the cap is 80",
		"d.big: 31 fields, the cap is 30",
		"d.long: 81 lines, the cap is 80",
	}
	if !slices.Equal(got, want) {
		t.Errorf("sample: %q", got)
	}
	got = sizeProblems(sample, map[string]sizeException{
		"d.T.method": {82, "as it is"},
		"d.big":      {30, "grew"},
		"d.long":     {90, ""},
		"d.fits":     {80, "no longer over"},
		"d.gone":     {99, "no longer there"},
	})
	want = []string{
		"d.big: 31 fields, its exception allows 30",
		"d.fits: its exception is left over",
		"d.gone: its exception is left over",
		"d.long: its exception does not say why",
	}
	if !slices.Equal(got, want) {
		t.Errorf("sample with exceptions: %q", got)
	}
}
