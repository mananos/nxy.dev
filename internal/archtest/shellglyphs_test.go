package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// cmdGlyphs are the symbols beyond ASCII that nxy shell may draw: those seen
// well on cmd (conhost), and the letters and marks of Spanish. The quadrant
// blocks come out as "?" there.
const cmdGlyphs = "áéíóúüñÁÉÍÓÚÜÑ¿¡«»" +
	"·×…—→←↑↓‹›≈" +
	"─━│┃┘┛├┣┤┫╭╮╰╯┬" +
	"▀▄█▌▐" +
	"○●✓"

// notDrawn are the runes of a file that are read and never drawn.
var notDrawn = map[string]string{
	"internal/host/pi/secrets.go": "\u2019", // an apostrophe in a name of file
}

// badGlyphs are the runes of s that nxy shell may not draw. Spaces and what has
// no shape of its own are of who reads text, not of who draws it.
func badGlyphs(s, excused string) []rune {
	var out []rune
	for _, r := range s {
		if r < 0x80 || r == unicode.ReplacementChar || unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Mn) {
			continue
		}
		if !strings.ContainsRune(cmdGlyphs, r) && !strings.ContainsRune(excused, r) {
			out = append(out, r)
		}
	}
	return out
}

// TestShellGlyphs: the code, the catalogs and the drawings of nxy shell only
// use the symbols of the list.
func TestShellGlyphs(t *testing.T) {
	root := filepath.Join("..", "..")
	glob := func(pattern string) []string {
		files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in %s: %v", pattern, err)
		}
		return files
	}
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	check := func(path, text, excused string) {
		if bad := badGlyphs(text, excused); len(bad) > 0 {
			t.Errorf("%s: %q is not in the list: %.60q", path, string(bad), text)
		}
	}

	patterns := []string{shellFiles, "internal/shell/input/*.go"}
	for _, pkg := range shellPackages {
		patterns = append(patterns, pkg+"/*.go")
	}
	for _, pattern := range patterns {
		for _, path := range glob(pattern) {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			name, _ := filepath.Rel(root, path)
			name = filepath.ToSlash(name)
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && (lit.Kind == token.STRING || lit.Kind == token.CHAR) {
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					check(name, s, notDrawn[name])
				}
				return true
			})
		}
	}
	// the drawings, and only they, are also made of braille
	var braille strings.Builder
	for r := rune(0x2800); r <= 0x28ff; r++ {
		braille.WriteRune(r)
	}
	for pattern, excused := range map[string]string{
		"internal/words/locales/*.json": "",
		"internal/shell/brand/*.json":   braille.String(),
	} {
		for _, path := range glob(pattern) {
			for i, line := range strings.Split(read(path), "\n") {
				check(fmt.Sprintf("%s:%d", filepath.Base(path), i+1), line, excused)
			}
		}
	}

	if bad := badGlyphs("\u2800\u28f4\u28ff", ""); len(bad) != 3 {
		t.Errorf("braille passes outside the drawings: %q", string(bad))
	}
	if bad := badGlyphs("▘▚▟✗•−", ""); len(bad) != 6 {
		t.Errorf("passes: %q", string(bad))
	}
}
