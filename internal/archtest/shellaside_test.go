package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// asideDir is the folder whose loop is the only one that touches its state.
const asideDir = "internal/app/shell"

// runsApart are the methods whose argument runs apart from the loop.
var runsApart = []string{"aside", "apart"}

// openRuns are the arguments of open that run apart: the list and the miss.
var openRuns = []int{4, 5}

// asideProblems are, in a file of the shell, what runs apart and could touch the
// state of the loop: what is given to aside or apart, or as the miss of open,
// names the receiver of its method outside the function that goes back to the
// loop, the one that takes a *shell; it is not written there, so it cannot be
// seen; a method of shell that returns a function, which is what runs apart
// (the *Options, applier), has one inside that names the receiver; or a method
// of shell starts a goroutine by itself.
func asideProblems(src string) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Body == nil || len(fn.Recv.List[0].Names) == 0 {
			continue
		}
		r := fn.Recv.List[0].Names[0].Name
		say := func(n ast.Node, what string) {
			problems = append(problems, fmt.Sprintf("%s: line %d: %s", fn.Name.Name, fset.Position(n.Pos()).Line, what))
		}
		ofShell := receiver(fn.Recv.List[0].Type) == "shell"
		if ofShell && returnsFunc(fn) {
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					if !takesShell(n) {
						if use := names(n.Body, r); use != nil {
							say(use, "what it returns runs apart and names "+r)
						}
					}
					return false
				case *ast.ReturnStmt:
					for _, result := range n.Results {
						if sel, ok := result.(*ast.SelectorExpr); ok {
							say(sel, "what it returns has to be written there")
						}
					}
				}
				return true
			})
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.GoStmt:
				if ofShell && fn.Name.Name != "aside" {
					say(n, "a goroutine that is not started by aside")
				}
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				opens := ofShell && sel.Sel.Name == "open"
				if !opens && !slices.Contains(runsApart, sel.Sel.Name) {
					return true
				}
				for i, arg := range n.Args {
					if opens && !slices.Contains(openRuns, i) {
						continue
					}
					lit, ok := arg.(*ast.FuncLit)
					if !ok {
						// open is also given what a method returns, checked
						// there, or nothing
						if _, call := arg.(*ast.CallExpr); !opens || !call && !isNil(arg) {
							say(arg, "what "+sel.Sel.Name+" runs has to be written there")
						}
						continue
					}
					if use := names(lit.Body, r); use != nil && !takesShell(lit) {
						say(use, "what "+sel.Sel.Name+" runs names "+r)
					}
				}
			}
			return true
		})
	}
	return problems, nil
}

// returnsFunc reports whether fn gives a function written as its type.
func returnsFunc(fn *ast.FuncDecl) bool {
	return fn.Type.Results != nil && slices.ContainsFunc(fn.Type.Results.List, func(f *ast.Field) bool {
		_, ok := f.Type.(*ast.FuncType)
		return ok
	})
}

func isNil(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}

// names is the first use of name in what runs apart, nil if there is none. What
// is in a function that takes a *shell runs in the loop.
func names(body ast.Node, name string) ast.Node {
	var use ast.Node
	var look func(ast.Node) bool
	look = func(n ast.Node) bool {
		if use != nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return !takesShell(n)
		case *ast.SelectorExpr: // not the name of a field
			ast.Inspect(n.X, look)
			return false
		case *ast.Ident:
			if n.Name == name {
				use = n
			}
		}
		return true
	}
	ast.Inspect(body, look)
	return use
}

func takesShell(f *ast.FuncLit) bool {
	return slices.ContainsFunc(f.Type.Params.List, func(p *ast.Field) bool {
		star, ok := p.Type.(*ast.StarExpr)
		return ok && receiver(star) == "shell"
	})
}

func TestShellAside(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(asideDir), "*.go"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no files in %s: %v", asideDir, err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		problems, err := asideProblems(string(src))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range problems {
			t.Errorf("%s: %s", filepath.Base(path), p)
		}
	}

	sample := `package p
func (s *shell) good() {
	n := s.n
	s.aside(func(ctx context.Context, back comeBack) {
		v := read(n, x.s)
		back(func(s *shell) outcome { s.n = v; return redraw })
	})
}
func (s *shell) reads() {
	s.aside(func() { read(s.n) })
}
func (s *shell) writes() {
	s.apart(func() change {
		f := func() { s.n = 1 }
		return change{}
	})
}
func (s *shell) hidden(run func()) {
	s.aside(run)
}
func (s *shell) alone() {
	go wait()
}
func (p *picker) free() {
	go wait()
}
func (s *shell) options() func() []option {
	effort := s.effort
	return func() []option {
		return []option{
			{value: effort, then: func(s *shell) { s.n = 1 }},
			{set: func() error { return set(s.effort) }},
		}
	}
}
func (s *shell) bound() func() {
	return s.reads
}
func (s *shell) opens() {
	s.open(kind, s.title, s.search, s.value, s.options(), nil)
	s.open(kind, "", "", "", list, func(p *picker) string { return s.why })
}
`
	got, err := asideProblems(sample)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"reads: line 10: what aside runs names s",
		"writes: line 14: what apart runs names s",
		"hidden: line 19: what aside runs has to be written there",
		"alone: line 22: a goroutine that is not started by aside",
		"options: line 32: what it returns runs apart and names s",
		"bound: line 37: what it returns has to be written there",
		"opens: line 41: what open runs has to be written there",
		"opens: line 41: what open runs names s",
	}
	if !slices.Equal(got, want) {
		t.Errorf("sample: %q", got)
	}
}
