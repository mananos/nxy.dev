package syntax

import (
	"slices"
	"strings"
	"testing"
)

func TestSyntax(t *testing.T) {
	// read returns the tokens that have a color of the lines of a text, as
	// "kind:text", and checks that nothing of a line is lost.
	read := func(t *testing.T, name string, rows ...string) []string {
		t.Helper()
		kinds := map[Kind]string{Keyword: "k", Name: "n", String: "s", Number: "d", Comment: "c", Added: "+", Removed: "-"}
		var st State
		var out []string
		for _, r := range rows {
			var tokens []Token
			tokens, st = Line(Find(name), r, st)
			var whole strings.Builder
			for _, k := range tokens {
				whole.WriteString(k.Text)
				if k.Kind != Plain {
					out = append(out, kinds[k.Kind]+":"+k.Text)
				}
			}
			if whole.String() != r {
				t.Errorf("%s: %q became %q", name, r, whole.String())
			}
		}
		return out
	}
	for _, c := range []struct {
		name, lang string
		rows, want []string
	}{
		{"go", "go", []string{`func Total(x int) { return 0x1F + f("a\"b", 'c') } // sum`},
			[]string{"k:func", "n:Total", "k:return", "d:0x1F", "n:f", `s:"a\"b"`, "s:'c'", "c:// sum"}},
		{"a comment of several lines", "js", []string{"a /* one", "return two", "*/ const x"},
			[]string{"c:/* one", "c:return two", "c:*/", "k:const"}},
		{"a text of several lines", "py", []string{`x = """a`, "# not a comment", `""" # yes`},
			[]string{`s:"""a`, "s:# not a comment", `s:"""`, "c:# yes"}},
		{"a backquoted text", "go", []string{"a := `x", "if` + b"}, []string{"s:`x", "s:if`"}},
		{"a text left open ends with its line", "go", []string{`a := "x`, "if b"}, []string{`s:"x`, "k:if"}},
		{"a lifetime of rust", "rust", []string{"fn f<'a>(c: char) { 'x' }"}, []string{"k:fn", "s:'x'"}},
		{"shell", "bash", []string{`echo ${#a} "$b" # c`}, []string{`s:"$b"`, "c:# c"}},
		{"sql", "sql", []string{"SELECT a FROM t -- b"}, []string{"k:SELECT", "k:FROM", "c:-- b"}},
		{"json", "json", []string{`{"a": "b", "c": [1, true]}`}, []string{`n:"a"`, `s:"b"`, `n:"c"`, "d:1", "k:true"}},
		{"yaml", "yml", []string{"name: x#y # c"}, []string{"n:name", "c:# c"}},
		{"toml", "toml", []string{`size = 10`}, []string{"n:size", "d:10"}},
		{"html", "html", []string{`<a href="x">don't</a> <!-- b -->`},
			[]string{"k:a", "n:href", `s:"x"`, "k:a", "c:<!-- b -->"}},
		{"css", "css", []string{`a { margin-top: 2px; } /* b */`}, []string{"n:margin-top", "d:2px", "c:/* b */"}},
		{"diff", "diff", []string{"@@ -1 +1 @@", "-a", "+b", " c"}, []string{"c:@@ -1 +1 @@", "-:-a", "+:+b"}},
		{"unknown", "brainfuck", []string{`return "a" // b`}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := read(t, c.lang, c.rows...); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}

	for _, name := range strings.Fields("go js ts python rust java c c# php ruby sh sql json yaml toml html css diff Golang TSX yml") {
		if Find(name) == nil {
			t.Errorf("%s: unknown", name)
		}
	}
	for _, path := range []string{"a/b.go", `c:\x\y.TS`, "z.py", "q.cs", "s.h", "t.rb", "u.md.yaml"} {
		if ForFile(path) == nil {
			t.Errorf("%s: unknown", path)
		}
	}
	if Find("") != nil || ForFile("Makefile") != nil || ForFile("a.go/readme") != nil {
		t.Error("a language was made up")
	}
}
