package pi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/scout"
)

// sent is what a request to the model weighed, as testdata/provider.ts noted it.
type sent struct {
	System, Tools, Messages int // in characters
	Start                   string
}

// tokens estimates them at four characters each.
func tokens(chars int) int { return (chars + 3) / 4 }

// TestPiSavings sends the same scripted tasks to the installed Pi with and
// without the tools that spend less, and prints what was sent: it calls no model
// and needs no account. The table of docs/shell.md is what it prints. It only
// runs on request: NXY_PI_TREE=1.
func TestPiSavings(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := filepath.Abs(filepath.Join("testdata", "provider.ts"))
	if err != nil {
		t.Fatal(err)
	}
	saved := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", "filter", "testdata", "trim", name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}

	// the project of every task: what emit.js prints and some code with "Total"
	files := map[string]string{
		"package.json": `{"scripts":{"test":"node emit.js"}}`,
		"emit.js":      `process.stdout.write(require("node:fs").readFileSync(process.argv[2])); process.exitCode = Number(process.argv[3]);`,
	}
	for _, name := range []string{"go_ok", "go_fail", "node_ok", "node_fail", "jest_fail", "npm_install", "tsc_fail", "cargo_build_fail"} {
		files["salidas/"+name] = saved(name + ".txt")
	}
	// two suites longer than what Pi hands the model, 2000 lines or 50 KB: one
	// passes and the other has a few failures in the middle
	suite := func(failing ...int) string {
		var b strings.Builder
		for i := 1; i <= 1500; i++ {
			fmt.Fprintf(&b, "=== RUN   TestCase%04d\n", i)
			result := "PASS"
			if slices.Contains(failing, i) {
				result = "FAIL"
				fmt.Fprintf(&b, "    cart_test.go:%d: Total = %d, want %d\n", i, i, 2*i)
			}
			fmt.Fprintf(&b, "--- %s: TestCase%04d (0.00s)\n", result, i)
		}
		if len(failing) > 0 {
			return b.String() + "FAIL\nFAIL\tshop/cart\t0.412s\nFAIL\n"
		}
		return b.String() + "PASS\nok  \tshop/cart\t0.412s\n"
	}
	files["salidas/big_ok"], files["salidas/big_fail"] = suite(), suite(700, 750, 800)
	code := "package cart\n\n// Total adds up the lines of the cart.\nfunc Total(lines []int) (total int) {\n\tfor _, l := range lines {\n\t\ttotal += l\n\t}\n\treturn total\n}\n"
	files["cart/total.go"] = code
	for i := range 12 {
		files[fmt.Sprintf("cart/use%02d.go", i)] = fmt.Sprintf("package cart\n\n// Report%d writes the Total of an order.\nfunc Report%d(lines []int) int {\n\treturn Total(lines) // Total before taxes\n}\n", i, i)
	}
	places := []scout.Place{
		{Path: "cart/total.go", Line: 4, Kind: "function", Name: "Total", Text: "func Total(lines []int) (total int) {"},
		{Path: "cart/use00.go", Line: 5, Kind: "use", Text: "return Total(lines) // Total before taxes"},
		{Path: "cart/use01.go", Line: 5, Kind: "use", Text: "return Total(lines) // Total before taxes"},
	}

	step := func(tool string, input map[string]any) []any { return []any{tool, input} }
	run := func(file string, code int) []any {
		return step("bash", map[string]any{"command": "npm test --silent -- salidas/" + file + " " + strconv.Itoa(code)})
	}
	guion := func(steps ...[]any) string {
		b, _ := json.Marshal(steps)
		return "guion " + string(b)
	}
	read := step("read", map[string]any{"path": "cart/total.go"})
	chatter := []string{"hola", "qué es un carrito", "gracias"}

	tasks := []struct {
		name          string
		before, after []string
	}{
		{"Pruebas que pasan (`go test -v`, 83 renglones)", []string{guion(run("go_ok", 0))}, nil},
		{"Pruebas que pasan (`node --test`, 48 renglones)", []string{guion(run("node_ok", 0))}, nil},
		{"Pruebas que fallan (`go test -v`, 123 renglones)", []string{guion(run("go_fail", 1))}, nil},
		{"Pruebas que fallan (`node --test`, 113 renglones)", []string{guion(run("node_fail", 1))}, nil},
		{"Pruebas que fallan (`jest --verbose`, 98 renglones)", []string{guion(run("jest_fail", 1))}, nil},
		{"Instalación (`npm install`, 7 renglones)", []string{guion(run("npm_install", 0))}, nil},
		{"Compilación rota (`tsc`, 13 renglones)", []string{guion(run("tsc_fail", 2))}, nil},
		{"Compilación rota (`cargo build`, 9 renglones)", []string{guion(run("cargo_build_fail", 101))}, nil},
		{"Suite grande que pasa (3002 renglones)", []string{guion(run("big_ok", 0))}, nil},
		{"Suite grande con 3 fallas en el medio (3006 renglones)", []string{guion(run("big_fail", 1))}, nil},
		{"Ubicar código (`grep` y leer / `nxy_locate` y leer)",
			[]string{guion(step("bash", map[string]any{"command": "grep -rn Total cart"}), read)},
			[]string{guion(step("nxy_locate", map[string]any{"query": "Total"}), read)}},
		{"Pide la salida entera (`go test -v` que falla)",
			[]string{guion(run("go_fail", 1))},
			[]string{guion(run("go_fail", 1), step("nxy_output", map[string]any{"id": "$id"}))}},
		{"Charla corta sin comandos (3 mensajes)", chatter, nil},
	}

	// measure holds one chat and returns what each of its requests sent.
	measure := func(t *testing.T, before bool, messages []string) []sent {
		t.Helper()
		dir, agent := t.TempDir(), t.TempDir()
		for name, content := range files {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, path, content)
		}
		log := filepath.Join(t.TempDir(), "sizes.jsonl")
		o := Options{
			Dir: dir, Model: "prueba/prueba", Words: es, Mode: chat.ModeYolo,
			Env:     []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1", "NXY_TEST_SIZES=" + log},
			Locator: &fakeLocator{found: places},
			argv:    append(install.Argv(), "--extension", provider),
		}
		if before {
			o.noSavers, o.Trim = true, func() bool { return false }
		}
		s, err := Open(o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		c := &client{t: t, s: s}
		for _, message := range messages {
			from := c.count(chat.TurnEnded)
			c.send(message)
			timeout := time.After(treeWait)
			for c.count(chat.TurnEnded) == from {
				select {
				case e, ok := <-s.Events():
					if !ok {
						t.Fatalf("events closed: %+v", c.events)
					}
					c.events = append(c.events, e)
					c.chat.Apply(e)
					if e.Type == chat.Question || e.Type == chat.ToolEnded && e.Failed && !strings.Contains(e.Text, "exited with code") {
						t.Fatalf("%s: %+v", message, e)
					}
				case <-timeout:
					t.Fatalf("the turn did not end: %+v", c.events)
				}
			}
		}
		f, err := os.Open(log)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var out []sent
		lines := bufio.NewScanner(f)
		lines.Buffer(nil, 8<<20)
		for lines.Scan() {
			var one sent
			if err := json.Unmarshal(lines.Bytes(), &one); err != nil {
				t.Fatal(err)
			}
			// the start of the chat is the same in every request of it
			if len(out) > 0 && one.Start != out[0].Start {
				t.Errorf("request %d changed the start:\n%s\n%s", len(out)+1, out[0].Start, one.Start)
			}
			out = append(out, one)
		}
		return out
	}
	total := func(requests []sent) (n int) {
		for _, r := range requests {
			n += tokens(r.System) + tokens(r.Tools) + tokens(r.Messages)
		}
		return n
	}

	table := []string{
		"| Tarea | Pedidos | Antes | Después | Diferencia | En cada pedido que siga | Para compensar 10 pedidos sin recorte |",
		"| --- | --- | --- | --- | --- | --- | --- |",
	}
	var start []string
	extra := 0 // what the new tools add to every request
	for _, task := range tasks {
		if task.after == nil {
			task.after = task.before
		}
		before, after := measure(t, true, task.before), measure(t, false, task.after)
		if len(before) == 0 || len(after) == 0 {
			t.Fatalf("%s: nothing noted", task.name)
		}
		b, a := before[len(before)-1], after[len(after)-1]
		if start == nil {
			extra = tokens(a.Tools) - tokens(b.Tools)
			start = []string{
				fmt.Sprintf("Texto inicial: %d tokens antes y %d después.", tokens(b.System), tokens(a.System)),
				fmt.Sprintf("Herramientas declaradas: %d tokens antes y %d después: %d más en cada pedido.",
					tokens(b.Tools), tokens(a.Tools), extra),
			}
			if b.System != a.System || a.Tools <= b.Tools {
				t.Errorf("start: %q", start)
			}
		}
		pedidos := strconv.Itoa(len(after))
		if len(before) != len(after) {
			pedidos = fmt.Sprintf("%d → %d", len(before), len(after))
		}
		// what a later request of the same chat sends more, or less, tools included
		next := tokens(a.Tools) + tokens(a.Messages) - tokens(b.Tools) - tokens(b.Messages)
		pays := "nunca"
		if next < 0 {
			n := (10*extra - next - 1) / -next
			pays = fmt.Sprintf("%d pedidos", n)
			if n == 1 {
				pays = "1 pedido"
			}
		}
		table = append(table, fmt.Sprintf("| %s | %s | %d | %d | %+d | %+d | %s |",
			task.name, pedidos, total(before), total(after), total(after)-total(before), next, pays))
	}
	t.Logf("tokens estimados (caracteres / 4)\n%s\n\n%s", strings.Join(start, "\n"), strings.Join(table, "\n"))
}
