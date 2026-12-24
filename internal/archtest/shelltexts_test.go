package archtest

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// shellPackages take every text the person reads from internal/words.
var shellPackages = []string{"internal/shell/render", "internal/app/shell", "internal/app/conversation",
	"internal/session", "internal/store/sessions"}

// notTexts are the literals with letters that nobody reads as a text, each with
// why it is here. One that is no longer in the code is to be removed.
var notTexts = map[string]string{
	"bash":          "name of a tool",
	"command":       "field of the input of a tool",
	"path":          "field of the input of a tool",
	"file_path":     "field of the input of a tool",
	"pattern":       "field of the input of a tool",
	"warning":       "level of a notice",
	"error":         "level of a notice",
	"note":          "level of a notice",
	"]PX^_":         "bytes after ESC that start a string to the terminal",
	"k":             "unit of tokens, the same in every language",
	"M":             "unit of tokens, the same in every language",
	"model":         "name of a command",
	"effort":        "name of a command",
	"help":          "name of a command",
	"sessions":      "name of a command",
	"rename":        "name of a command",
	"exit":          "name of a command",
	".jsonl":        "end of the name of a file",
	".lock":         "end of the name of a file",
	".summary.json": "end of the name of a file",
	"windows":       "name of a system",
	"proyecto":      "name of a folder on disk, part of the path",
	"CON":           "file name Windows keeps for a device",
	"PRN":           "file name Windows keeps for a device",
	"AUX":           "file name Windows keeps for a device",
	"NUL":           "file name Windows keeps for a device",
	"COM":           "file name Windows keeps for a device",
	"LPT":           "file name Windows keeps for a device",

	`^/[\p{L}\p{N}_.:-]+$`: "pattern of a command",
	"m":                    "end of an order to the terminal that changes the style",

	`^#{1,6}\s+(.*)$`:           "pattern of markdown",
	`^(\s*)[-*+]\s+(.*)$`:       "pattern of markdown",
	`^(\s*\d{1,9}[.)]\s+)(.*)$`: "pattern of markdown",
	"^\\s*(```|~~~)":            "pattern of markdown",
}

var (
	verbs    = regexp.MustCompile(`%[-+# 0-9.*]*[a-zA-Z]`)
	orders   = regexp.MustCompile("\x1b\\[[?0-9;]*[A-Za-z]?")
	dataName = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
)

// hasWords reports whether a literal has letters that are not part of a format
// or of an order to the terminal.
func hasWords(s string) bool {
	s = orders.ReplaceAllString(verbs.ReplaceAllString(s, ""), "")
	return strings.ContainsFunc(s, unicode.IsLetter)
}

// wantedData are the data a key asks for, in both languages; false if it is no key.
func wantedData(catalogs []map[string]string, key string) ([]string, bool) {
	var names []string
	for _, c := range catalogs {
		found := false
		for _, k := range []string{key, key + ".one", key + ".many"} {
			text, ok := c[k]
			if !ok {
				continue
			}
			found = true
			for _, m := range dataName.FindAllStringSubmatch(text, -1) {
				names = append(names, m[1])
			}
			if k != key {
				names = append(names, "n") // it is what chooses the form
			}
		}
		if !found {
			return nil, false
		}
	}
	slices.Sort(names)
	return slices.Compact(names), true
}

// textProblems is everything wrong with the literals of a file. used collects
// the exceptions that are in it.
func textProblems(src string, catalogs []map[string]string, used map[string]bool) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	bad := func(n ast.Node, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("line %d: ", fset.Position(n.Pos()).Line)+fmt.Sprintf(format, args...))
	}
	literal := func(e ast.Expr) (string, bool) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(lit.Value)
		return s, err == nil
	}
	checked := map[ast.Expr]bool{} // keys and names of data of a call
	caused := map[ast.Expr]bool{}  // faults that are given their cause
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.Field:
			return n.Tag == nil
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "Because" {
				caused[sel.X] = true // seen before the fault inside it
			}
			if !ok || sel.Sel.Name != "Say" && sel.Sel.Name != "NewFault" || len(n.Args) == 0 {
				return true
			}
			key, ok := literal(n.Args[0])
			if !ok {
				if len(n.Args) > 1 {
					bad(n, "data for a key that is not written here")
				}
				return true
			}
			checked[n.Args[0]] = true
			want, ok := wantedData(catalogs, key)
			if !ok {
				bad(n, "no such key: %q", key)
				return true
			}
			var given []string
			if caused[n] {
				given = append(given, "cause")
			}
			for i := 1; i < len(n.Args); i += 2 {
				name, ok := literal(n.Args[i])
				if !ok || i+1 == len(n.Args) {
					bad(n, "%s: data go as pairs of a written name and a value", key)
					continue
				}
				checked[n.Args[i]] = true
				given = append(given, name)
			}
			slices.Sort(given)
			if !slices.Equal(given, want) {
				bad(n, "%s: given %v, it asks for %v", key, given, want)
			}
		case *ast.BasicLit:
			s, ok := literal(n)
			if !ok || checked[n] || !hasWords(s) {
				return true
			}
			if _, ok := notTexts[s]; ok {
				used[s] = true
				return true
			}
			switch want, ok := wantedData(catalogs, s); {
			case !ok:
				bad(n, "a text in the code: %q", s)
			case len(want) > 0:
				bad(n, "%s: without its data %v", s, want)
			}
		}
		return true
	})
	return problems
}

func TestShellTexts(t *testing.T) {
	var catalogs []map[string]string
	for _, lang := range []string{"es", "en"} {
		b, err := os.ReadFile(filepath.Join("..", "words", "locales", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var texts map[string]string
		if err := json.Unmarshal(b, &texts); err != nil {
			t.Fatal(err)
		}
		catalogs = append(catalogs, texts)
	}
	used := map[string]bool{}
	for _, pkg := range shellPackages {
		files, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(pkg), "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in %s: %v", pkg, err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range textProblems(string(src), catalogs, used) {
				t.Errorf("%s: %s", filepath.ToSlash(path), p)
			}
		}
	}
	for s := range notTexts {
		if !used[s] {
			t.Errorf("%q is in the list and not in the code", s)
		}
	}

	fake := []map[string]string{
		{"a": "hola {name}", "b": "chau", "c.c": "por {cause}", "n.one": "uno", "n.many": "{n}"},
		{"a": "hi {name}", "b": "bye", "c.c": "of {cause}", "n.one": "one", "n.many": "{n}"},
	}
	file := func(body string) string { return "package p\nfunc f() {\n" + body + "\n}" }
	good := `w.Say("a", "name", x); w.Say("b"); w.Say("n", "n", 2); words.NewFault("c.c").Because(err); _ = "b"; w.Say(k); _ = "\x1b[%dA · %d%%"`
	if p := textProblems(file(good), fake, map[string]bool{}); len(p) > 0 {
		t.Errorf("good code: %v", p)
	}
	for name, bad := range map[string]string{
		"a loose text":            `_ = "Trabajando…"`,
		"one letter":              `_ = " y "`,
		"a text in a map":         `_ = map[int]string{1: "Frenado."}`,
		"no such key":             `w.Say("c")`,
		"missing datum":           `w.Say("a")`,
		"other datum":             `w.Say("a", "nombre", x)`,
		"extra datum":             `w.Say("b", "name", x)`,
		"plural without n":        `w.Say("n")`,
		"name without data":       `w.Say("a", "name")`,
		"key without data":        `_ = "a"`,
		"data for any key":        `w.Say(k, "name", x)`,
		"fault without its cause": `words.NewFault("c.c")`,
		"a cause it does not say": `words.NewFault("b").Because(err)`,
	} {
		if p := textProblems(file(bad), fake, map[string]bool{}); len(p) == 0 {
			t.Errorf("%s: passes", name)
		}
	}
	if p := textProblems(file(`w.Say("b")`), []map[string]string{fake[0], {}}, map[string]bool{}); len(p) == 0 {
		t.Error("a key of one language passes")
	}
}
