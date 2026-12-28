package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// serverPrograms are the programs of the table of internal/filter that change a
// server, read from its code.
func serverPrograms(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../filter/servers.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	ast.Inspect(file, func(n ast.Node) bool {
		literal, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		table, ok := literal.Type.(*ast.MapType)
		if !ok {
			return true
		}
		if value, ok := table.Value.(*ast.Ident); !ok || value.Name != "service" {
			return true
		}
		for _, element := range literal.Elts {
			key := element.(*ast.KeyValueExpr).Key.(*ast.BasicLit)
			name, err := strconv.Unquote(key.Value)
			if err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		return false
	})
	if len(names) < 20 {
		t.Fatalf("the table of internal/filter/servers.go was not read: %q", names)
	}
	// they reach another machine without being in the table
	return append(names, "ssh", "scp", "rsync")
}

// The guide of the shell says what each mode asks, and no document offers the
// option that the modes took the place of.
func TestShellModesGuide(t *testing.T) {
	const guidePath = "../../docs/shell.md"
	b, err := os.ReadFile(guidePath)
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n## Modos\n")
	if !found {
		t.Fatal("docs/shell.md has no section Modos")
	}
	section, _, _ = strings.Cut(section, "\n## ")

	wanted := []string{"Manual", "Dinámico", "`dynamic`", "Yolo", "shell.mode", "--mode",
		"| Acción | Manual | Dinámico | Auto | Yolo |", "| Servidores", "| Programas que nxy no conoce",
		"Comandos comunes", "Para quién", "bloqueado", "Qué riesgo queda", "./deploy.sh", "npm run deploy",
		"Se revisa", "### Qué revisa Auto", "Qué se le manda", "Lo decidís siempre vos", "20 segundos",
		"**Lo que gasta.**", "de revisar", "se puede equivocar", "No las reconoce todas"}
	for _, name := range serverPrograms(t) {
		wanted = append(wanted, "`"+name+"`")
	}
	for _, text := range wanted {
		if !strings.Contains(section, text) {
			t.Errorf("the section Modos of docs/shell.md does not say %q", text)
		}
	}

	documents, err := filepath.Glob("../../docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range append(documents, "../../README.md") {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		said := 0
		for i, line := range strings.Split(string(b), "\n") {
			if !strings.Contains(line, "--no-ask") {
				continue
			}
			said++
			if !strings.Contains(line, "--mode yolo") {
				t.Errorf("%s:%d: --no-ask without --mode yolo, which replaces it", path, i+1)
			}
		}
		if filepath.Base(path) == "shell.md" && said != 1 {
			t.Errorf("docs/shell.md says what replaces --no-ask %d times, not once", said)
		}
	}
}
