package render

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/goldentest"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The screens of the shell as they are, kept in testdata/golden/render: what is
// seen, where the cursor is and the sum of what is written to the terminal, which
// has the colors and the moves of the cursor. They say nothing of what is right:
// they are for the drawing to be moved around without any of it changing.

// pinnedNow is the clock of the frames. The time zone is pinned with it, for all
// the tests of the package: the light of who works goes by the absolute time, and
// the hours shown go by the local one.
var pinnedNow = func() time.Time {
	time.Local = time.FixedZone("frames", -3*60*60)
	return time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)
}()

// ago is a time d before the clock.
func ago(d time.Duration) time.Time { return pinnedNow.Add(-d) }

// pinned is one screen as it is kept.
type pinned struct {
	Step   string `json:"step,omitempty"`
	Screen string `json:"screen"`
	Cursor string `json:"cursor"`
	Sum    string `json:"sum"`
	Said   string `json:"said,omitempty"` // what was answered to the step
}

func sum(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:16] }

// seenOn is what is on s after raw was written to it.
func seenOn(s *screen, step, raw string) pinned {
	s.t.Helper()
	// what a resize of the terminal took off is not of the painter
	before := s.History()
	s.write(raw)
	if s.History() != before {
		s.t.Errorf("%s: something scrolled off", step)
	}
	_, height := s.Size()
	rows := make([]string, height)
	for y := range rows {
		rows[y] = strings.TrimRight(s.Row(y), " ")
	}
	cursor := "hidden"
	if !s.CursorHidden() {
		row, col := s.Cursor()
		cursor = fmt.Sprintf("%d,%d", row, col)
	}
	return pinned{Step: step, Screen: strings.Join(rows, "\n"), Cursor: cursor, Sum: sum(raw)}
}

// shot is a screen to draw: what there is to draw and, if something was done on
// the screen before, what.
type shot struct {
	view    View
	prepare func(p *Painter, v View)
	words   *words.Words // nil for Spanish
}

func chatted(events ...chat.Event) chat.Chat {
	var c chat.Chat
	at := ago(5 * time.Minute)
	for _, e := range events {
		c.ApplyAt(e, at)
		at = at.Add(2 * time.Second)
	}
	return c
}

var (
	turnStarted = chat.Event{Type: chat.TurnStarted}
	turnDone    = chat.Event{Type: chat.TurnEnded, Result: chat.Done}
)

func userSaid(s string) chat.Event { return chat.Event{Type: chat.User, Text: s} }

func answerSaid(id, s string) chat.Event { return chat.Event{Type: chat.Text, ID: id, Text: s} }

func called(id, name string, action chat.Action, input string) chat.Event {
	return chat.Event{Type: chat.ToolStarted, ID: id, Tool: name, Action: action, Input: json.RawMessage(input)}
}

func ended(id string, e chat.Event) chat.Event {
	e.Type, e.ID = chat.ToolEnded, id
	return e
}

func asking(id string, a chat.Ask) chat.Event {
	return chat.Event{Type: chat.Question, ID: id, Question: &a}
}

func numbered(n int, format string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, format+"\n", i+1)
	}
	return b.String()
}

const markdownAnswer = "# Total del carrito\n\n" +
	"El total **no suma el envío** cuando el carrito está vacío: `total()` devuelve 0 antes de mirar la dirección, y eso se nota en la pantalla de pago.\n\n" +
	"- primero, el envío\n  - y dentro de él, el recargo\n1. después, los descuentos\n\n" +
	"> una cita que ocupa lo suyo\n\n" +
	"| archivo | qué hace | líneas |\n|---|---|---|\n| cart.go | suma los renglones del carrito | 120 |\n| ship.go | cotiza el envío | 48 |\n\n" +
	"```go\nfunc total(c Cart) int {\n\tif len(c.Items) == 0 {\n\t\treturn 0 // nada\n\t}\n\treturn sub(c) + send(c, \"ar\", 12.5)\n}\n```\n\n" +
	"```diff\n-viejo\n+nuevo\n```\n\n漢字 y 👩‍💻 ocupan dos celdas. Ver [la guía](https://example.com/guia)."

// talk is a conversation of a couple of turns, with what a panel tells of.
func talkOf(more ...chat.Event) chat.Chat {
	c := chatted(append([]chat.Event{
		{Type: chat.Model, Model: "casa/grande"}, {Type: chat.Effort, Effort: "medium"},
		turnStarted, userSaid("revisá el total del carrito"),
		{Type: chat.Thinking, ID: "1.0", Text: "miro dónde se suma\ny qué pasa sin envío"},
		answerSaid("1.1", markdownAnswer),
		turnDone,
		turnStarted, userSaid("arreglalo, y corré las pruebas\nsin tocar nada más"),
		answerSaid("2.0", "Voy con el cambio en el total."),
	}, more...)...)
	c.Context = &chat.ContextUse{Used: ptr(36000), Window: ptr(200000)}
	c.Usage = chat.Spend{Cost: ptr(0.5)}
	return c
}

func chatView(c chat.Chat) View {
	return View{Chat: c, Title: "Total del carrito", Project: "tienda", Branch: "fix/envio", Now: pinnedNow}
}

func startView() View {
	return View{Project: "tienda", Branch: "fix/envio", Now: pinnedNow, ModelName: "Grande",
		Chat: chat.Chat{Model: "casa/grande", Effort: "medium"},
		Recents: Recents{Marked: 1, List: []Recent{{"Total del carrito", ago(time.Hour)}, {"Login con Google y con todo lo que hace falta para entrar", ago(24 * time.Hour)},
			{"Subir a Go 1.27", ago(72 * time.Hour)}, {"Sin fecha", time.Time{}}}}}
}

func commandList() *List {
	return &List{Title: "Comandos", Selected: 6, Total: 12, Entries: []ListEntry{
		{Name: "model", About: "elegir el modelo", Match: []int{0}}, {Name: "memory", About: "lo que se sabe del proyecto", Match: []int{0}},
		{Name: "effort", About: "cuánto piensa"}, {Name: "sessions", About: "las charlas guardadas"}, {Name: "rename", About: "cambiar el título"},
		{Name: "compact", About: "resumir la charla para hacer lugar, con un texto que no entra en un renglón angosto"},
		{Name: "move", About: "mover"}, {Name: "exit", About: "salir"},
	}}
}

func modelMenu(selected int) *Menu {
	entries := []MenuEntry{
		{Group: "casa", Text: "grande", Current: true, Levels: []string{"low", "medium", "high"}, Level: 1},
		{Group: "casa", Text: "chico", Levels: []string{"low", "high"}, Level: -1},
		{Group: "casa", Text: "un-modelo-de-nombre-muy-largo-que-empuja-las-columnas", Levels: []string{"low"}, Level: 0},
	}
	for i := range 20 {
		entries = append(entries, MenuEntry{Group: "otro", Text: fmt.Sprintf("modelo-%d", i+1)})
	}
	return &Menu{Kind: MenuModel, Title: "Elegí el modelo", Search: "su nombre", Entries: entries, All: entries, Selected: selected}
}

func pinnedPage() *Page {
	return &Page{Words: es, Title: "Ayuda", Columns: true, Lines: []string{
		"Para escribir", "Enter\tmanda el mensaje", "Ctrl+J o Shift+Enter\totro renglón, sin mandar lo que está escrito en la caja",
		" una nota que va debajo de las teclas", "Para mirar", "PgUp · PgDn\tsubir y bajar", "Ctrl+F\tbuscar en la charla", "Ctrl+O\tabrir lo largo",
		"Comandos", "/model\telegir", "/effort\tcuánto piensa", "/sessions\tcharlas", "/rename\ttítulo", "/exit\tsalir", "/help\testo",
	}}
}

func memoryOfProject() *Memory {
	m := &Memory{Words: es, Project: "tienda", Selected: 1}
	m.Sections = [MemorySections][]MemoryItem{
		{
			{ID: "1", Alias: "K1", Text: "Los importes van en centavos, nunca en decimales", Rule: true},
			{ID: "2", Alias: "K2", Text: "Una regla muy larga que no entra en un renglón y que al abrirse ocupa varios, con todo lo que responde y dónde vale",
				Question: "¿En qué moneda se guarda?", Rule: true, Where: []string{"cart.go", "ship.go"}, Used: 3, Cited: 2},
			{ID: "3", Alias: "K3", Text: "Sin dependencias nuevas", Rule: true},
		},
		{{ID: "4", Alias: "G1", Text: "Respondé en castellano", Rule: true, Global: true, Used: 1}},
		{{ID: "5", Alias: "A12", Text: "El envío se cotiza aparte", Files: []string{"ship.go"}, Seen: 4}},
	}
	for i := range 12 {
		m.Sections[MemoryRules] = append(m.Sections[MemoryRules], MemoryItem{ID: "r", Alias: fmt.Sprintf("K%d", i+4), Text: fmt.Sprintf("Regla número %d", i+4), Rule: true})
	}
	return m
}

const longCommand = "set -e\ncd /tmp/una/carpeta/muy/larga/que/no/entra/en/un/renglon/de/la/pantalla/angosta\ngo test ./... -run TestTotal -count=1\n\techo \x1b[2J listo"

// permissionOf is a turn that waits for the permission of a call.
func permissionFor(name, input string, a chat.Ask) chat.Chat {
	a.Kind, a.Title, a.Tool = chat.AskPermission, name, "t"
	return talkOf(called("t", name, chat.ActionRun, input), asking("q", a))
}

func question(a chat.Ask) chat.Chat { return talkOf(asking("q", a)) }

func askedShot(c chat.Chat, ask AskView) shot {
	ask.ID = "q"
	v := chatView(c)
	v.Ask, v.Text = &ask, "un borrador que no se ve"
	return shot{view: v}
}

// modeMenu is the list of /mode with Auto chosen, the one of box 1 of p-21.
func modeMenu(said *words.Words) *Menu {
	var entries []MenuEntry
	for _, m := range []string{"manual", "dynamic", "auto", "yolo"} {
		entries = append(entries, MenuEntry{Text: said.Say("shell.mode." + m), About: said.Say("shell.mode." + m + ".about"), Current: m == "manual"})
	}
	return &Menu{Kind: MenuMode, Title: said.Say("shell.menu.mode"), Entries: entries, All: entries, Selected: 2,
		Note: said.Say("shell.menu.in_use"), Help: said.Say("shell.menu.help_mode")}
}

// reviewShot is the question a review leaves to the person: the one of box 3,
// and that of box 4 for a review that failed.
func reviewShot(w *words.Words, failed bool) shot {
	command, review := "terraform apply -auto-approve", chat.Review{Reason: "cambia producción y sólo pediste corregir el total."}
	if failed {
		command, review = "npm install zod", chat.Review{Reason: "el modelo no contestó en 20 s", Failed: true}
	}
	c := permissionFor("bash", `{"command":"`+command+`"}`, chat.Ask{Message: command, Covers: chat.CoversCommand, Review: &review})
	s := askedShot(c, AskView{Selected: 1})
	s.words = w
	return s
}

// webShot is the question of the first search, the one of box 1.
func webShot(w *words.Words) shot {
	const query = "go context WithCancelCause"
	c := permissionFor("web_search", `{"query":"`+query+`"}`, chat.Ask{Message: query, Covers: chat.CoversCall,
		Search: &chat.Search{Query: query, Searcher: "Exa", Site: "exa.ai", Reuses: true}})
	s := askedShot(c, AskView{Selected: 1})
	s.words = w
	return s
}

// webEvents are a search of the web and the pages read, those of box 2.
func webEvents() []chat.Event {
	page := func(id, url string, part, parts int) []chat.Event {
		return []chat.Event{called(id, "fetch_content", chat.ActionWebRead, `{"url":"`+url+`"}`),
			ended(id, chat.Event{Web: &chat.Web{Pages: []chat.Page{{URL: url}}, Part: part, Parts: parts}})}
	}
	out := []chat.Event{
		called("w1", "web_search", chat.ActionWebSearch, `{"query":"go context WithCancelCause"}`),
		ended("w1", chat.Event{Web: &chat.Web{Searcher: "Exa", Found: ptr(5), Pages: []chat.Page{
			{URL: "https://pkg.go.dev/context", Title: "context package - Go Packages"},
			{URL: "https://go.dev/blog/context", Title: "Go Concurrency Patterns: Context"},
		}}}),
	}
	out = append(out, page("p1", "https://pkg.go.dev/context", 1, 4)...)
	return append(out, page("p2", "https://go.dev/blog/context", 0, 0)...)
}

// webFailedEvents are tools of the web that could not, those of box 3.
func webFailedEvents() []chat.Event {
	const search = `{"query":"router openwrt vlan"}`
	return []chat.Event{
		called("w1", "fetch_content", chat.ActionWebRead, `{"url":"http://192.168.0.1"}`),
		ended("w1", chat.Event{Failed: true, Blocked: true, Web: &chat.Web{Pages: []chat.Page{{URL: "http://192.168.0.1"}}, Reason: chat.WebLocal}}),
		called("w2", "web_search", chat.ActionWebSearch, search),
		ended("w2", chat.Event{Web: &chat.Web{Reason: chat.WebOffline}}),
		called("w3", "web_search", chat.ActionWebSearch, search),
		ended("w3", chat.Event{Web: &chat.Web{Searcher: "Exa", Reason: chat.WebLimit}}),
	}
}

func webSteps(w *words.Words, events []chat.Event) shot {
	return shot{view: chatView(chatted(append([]chat.Event{turnStarted}, events...)...)), words: w}
}

func manyOptions() chat.Ask {
	a := chat.Ask{Kind: chat.AskSelect, Title: "¿Cuál de todas las formas de cotizar el envío querés que use de acá en adelante?",
		Message: "Las opciones salen de lo que ya hay en ship.go."}
	for i := range 30 {
		a.Options = append(a.Options, fmt.Sprintf("opción %d, con su explicación que puede ser larga y seguir en otro renglón", i+1))
	}
	return a
}

// stepEvents are tools in every state they are told in.
func stepEvents() []chat.Event {
	return []chat.Event{
		called("r1", "read", chat.ActionRead, `{"path":"cart.go"}`), ended("r1", chat.Event{Count: ptr(120)}),
		called("r2", "read", chat.ActionRead, `{"path":"ship.go"}`), ended("r2", chat.Event{Count: ptr(48)}),
		called("r3", "read", chat.ActionRead, `{"path":"no.go"}`), ended("r3", chat.Event{Text: "no existe", Failed: true}),
		called("s1", "grep", chat.ActionSearch, `{"pattern":"total\\(","path":"internal/cart"}`), ended("s1", chat.Event{Count: ptr(7), Text: numbered(7, "cart.go:%d")}),
		called("s2", "grep", chat.ActionSearch, `{"pattern":"nada"}`), ended("s2", chat.Event{Count: ptr(0)}),
		called("s3", "nxy", chat.ActionSearch, `{"query":"envío"}`), ended("s3", chat.Event{Count: ptr(0)}),
		called("n1", "nxy", chat.ActionNote, `{"text":"el envío se cotiza aparte"}`), ended("n1", chat.Event{}),
		called("n2", "nxy", chat.ActionNote, `{"text":"sin guardar"}`), ended("n2", chat.Event{Text: "sin proyecto", Failed: true}),
		called("b1", "bash", chat.ActionRun, `{"command":"go test ./..."}`), ended("b1", chat.Event{Text: numbered(9, "ok paquete %d")}),
		called("b2", "bash", chat.ActionRun, `{"command":"go vet ./..."}`), ended("b2", chat.Event{Text: numbered(4, "falla %d"), Failed: true}),
		called("b3", "bash", chat.ActionRun, `{"command":"true"}`), ended("b3", chat.Event{}),
		called("b4", "read", chat.ActionRead, `{"path":".env"}`), ended("b4", chat.Event{Text: "nxy bloqueó esta herramienta: el archivo tiene claves y no se lee", Failed: true, Blocked: true}),
		called("d1", "bash", chat.ActionRun, `{"command":"rm -rf build"}`),
		asking("qd", chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm -rf build", Tool: "d1"}),
		{Type: chat.Answered, ID: "qd", Answer: &chat.Answer{Confirmed: ptr(false), Value: "no borres nada, mirá antes qué hay en la carpeta"}},
		ended("d1", chat.Event{Text: "La persona no dio permiso", Failed: true}),
		called("c1", "bash", chat.ActionRun, `{"command":"sleep 60"}`),
		asking("qc", chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "sleep 60", Tool: "c1"}),
		{Type: chat.Answered, ID: "qc", Answer: &chat.Answer{Cancelled: true}},
		ended("c1", chat.Event{Failed: true}),
		called("o1", "otra_herramienta", "", `{"n":12,"de":"algo"}`), ended("o1", chat.Event{Text: numbered(5, "salida %d")}),
		called("o2", "sin_nada", "", `{}`), ended("o2", chat.Event{}),
	}
}

// runningEvents are tools that go on: running with output, and waiting.
func runningEvents() []chat.Event {
	return []chat.Event{
		called("e1", "edit", chat.ActionEdit, `{"path":"cart.go"}`), ended("e1", chat.Event{Lines: &chat.Lines{Added: 3, Removed: 1}}),
		called("g1", "bash", chat.ActionRun, `{"command":"go test ./internal/cart/ -run TestTotalDelCarritoConEnvio -count=1 -v"}`),
		{Type: chat.ToolOutput, ID: "g1", Text: numbered(6, "=== RUN %d")},
		called("g2", "mirar", "", `{"path":"ship.go"}`),
	}
}

// cardEvents are edits with their lines: a short one, one with more than are
// shown, one with a single one more, a new file and one that failed.
func cardEvents() []chat.Event {
	edit := []chat.Change{
		{Sign: chat.ChangeKept, Number: 31, Text: "func total(c Cart) int {"},
		{Sign: chat.ChangeRemoved, Number: 32, Text: "\treturn sub(c) // sin envío"},
		{Sign: chat.ChangeAdded, Number: 32, Text: "\treturn sub(c) + send(c, \"ar\") // con envío"},
		{Sign: chat.ChangeCut},
		{Sign: chat.ChangeRemoved, Number: 139, Text: "/* un comentario"},
		{Sign: chat.ChangeAdded, Number: 140, Text: "/* otro comentario que sigue y es tan largo que no entra en el renglón de ninguna de las pantallas angostas"},
		{Sign: chat.ChangeAdded, Number: 141, Text: "   que termina acá */ var x = 1"},
		{Sign: chat.ChangeKept, Number: 142, Text: "}"},
	}
	var long []chat.Change
	for i := range cardRows + 10 {
		long = append(long, chat.Change{Sign: chat.ChangeAdded, Number: i + 1, Text: fmt.Sprintf("const c%d = %d", i+1, i)})
	}
	return []chat.Event{
		called("e1", "edit", chat.ActionEdit, `{"path":"cart.go"}`), ended("e1", chat.Event{Lines: &chat.Lines{Added: 3, Removed: 2}, Changes: edit}),
		called("e2", "write", chat.ActionEdit, `{"path":"tabla.go"}`), ended("e2", chat.Event{Lines: &chat.Lines{Added: 300}, Changes: long}),
		called("e3", "edit", chat.ActionEdit, `{"path":"uno.txt"}`), ended("e3", chat.Event{Lines: &chat.Lines{Added: outputLines + 1}, Changes: long[:outputLines+1]}),
		called("e4", "edit", chat.ActionEdit, `{"path":"no.go"}`), ended("e4", chat.Event{Text: "el texto no está", Failed: true, Changes: edit}),
	}
}

// shots are the screens drawn at every size, with a fresh view each time.
var shots = map[string]func() shot{
	"home": func() shot {
		v := startView()
		v.Trial, v.Mode, v.Hint = "2.9.0-rc.1", chat.ModeYolo, "hay una versión nueva"
		return shot{view: v}
	},
	"home-bare": func() shot { return shot{view: View{Text: "uno\ndos", Cursor: 5, Now: pinnedNow}} },
	"home-list": func() shot {
		v := startView()
		v.Text, v.Cursor, v.List = "/m", 2, commandList()
		return shot{view: v}
	},
	"home-menu": func() shot {
		v := startView()
		v.Menu = modelMenu(1)
		return shot{view: v}
	},
	"home-page": func() shot {
		v := startView()
		v.Pane = pinnedPage()
		return shot{view: v}
	},
	"home-memory": func() shot {
		v := startView()
		v.Pane = memoryOfProject()
		return shot{view: v}
	},
	"home-find": func() shot {
		v := startView()
		v.Find = &FindView{Text: "carro", Cursor: 5}
		return shot{view: v}
	},
	"chat": func() shot {
		c := talkOf(turnDone)
		c.ApplyAt(chat.Event{Type: chat.Notice, Level: "note", Text: "uso propio"}, ago(time.Minute))
		return shot{view: chatView(c)}
	},
	"chat-working": func() shot {
		v := chatView(talkOf(runningEvents()...))
		v.Animate, v.Text, v.Cursor = true, "y después, el descuento", 3
		return shot{view: v}
	},
	"chat-status": func() shot {
		v := chatView(talkOf(
			chat.Event{Type: chat.Notice, Level: "warning", Text: "falta algo:\n" + chat.Command + "instalar " + strings.Repeat("paquete ", 8) + "fin"},
			chat.Event{Type: chat.Compacted, Text: "resumen"},
			chat.Event{Type: chat.Retry, Retry: &chat.Attempt{Number: 2, Max: 3, DelayMS: 4000, Trouble: chat.TroubleServer, Error: "overloaded"}},
			chat.Event{Type: chat.Queue, Queue: &chat.Pending{Steering: []string{"mirá también el envío"}, FollowUp: []string{"después esto\ny aquello"}}},
		))
		v.Mode, v.Hint, v.Trial = chat.ModeYolo, "una pista\notra", "2.9.0-rc.1"
		return shot{view: v}
	},
	"chat-failed": func() shot {
		c := talkOf(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: chat.TroubleLimit, Text: "too many requests"})
		return shot{view: chatView(c)}
	},
	"chat-summing": func() shot {
		v := chatView(talkOf(chat.Event{Type: chat.Compacting}))
		v.SummingSince, v.Text, v.Cursor = ago(90*time.Second), strings.Repeat("un mensaje largo que se escribe mientras tanto ", 12), 40
		return shot{view: v}
	},
	"chat-sent": func() shot {
		v := chatView(talkOf(turnDone))
		v.Sent, v.Project = Sending{Text: "mandado recién", At: ago(3 * time.Second)}, ""
		return shot{view: v}
	},
	"chat-list": func() shot {
		v := chatView(talkOf(turnDone))
		v.Text, v.Cursor, v.List = "/", 1, commandList()
		return shot{view: v}
	},
	"steps": func() shot {
		return shot{view: chatView(chatted(append([]chat.Event{turnStarted}, stepEvents()...)...))}
	},
	"steps-auto": func() shot {
		reviewed := func(id, name string, action chat.Action, input string, end chat.Event) []chat.Event {
			return []chat.Event{called(id, name, action, input), {Type: chat.ToolReviewed, ID: id}, ended(id, end)}
		}
		events := []chat.Event{turnStarted, userSaid("Corregí el total del carrito y subilo")}
		events = append(events, reviewed("e", "edit", chat.ActionEdit, `{"path":"carrito/total.go"}`, chat.Event{
			Lines: &chat.Lines{Added: 2, Removed: 2}, Changes: []chat.Change{
				{Sign: chat.ChangeRemoved, Number: 43, Text: "\tfor _, it := range c.items {"},
				{Sign: chat.ChangeRemoved, Number: 44, Text: "\t\ttotal += it.Precio"},
				{Sign: chat.ChangeAdded, Number: 43, Text: "\tfor _, item := range c.items {"},
				{Sign: chat.ChangeAdded, Number: 44, Text: "\t\ttotal += item.Precio * Precio(item.Cantidad)"},
			}})...)
		events = append(events, reviewed("t", "bash", chat.ActionRun, `{"command":"go test ./carrito/"}`, chat.Event{Text: "ok"})...)
		events = append(events, reviewed("p", "bash", chat.ActionRun, `{"command":"git push origin fix/total"}`, chat.Event{Text: "fix/total -> fix/total"})...)
		c := chatted(append(events, answerSaid("1.0", "Listo: el total ya multiplica por la cantidad, y está subido a fix/total."), turnDone)...)
		c.Model, c.Effort = "anthropic/grande", "high"
		c.Context = &chat.ContextUse{Used: ptr(36000), Window: ptr(200000), Limit: ptr(172000)}
		c.Usage, c.Reviewing = chat.Spend{Cost: ptr(0.29)}, &chat.Spend{Cost: ptr(0.04)}
		return shot{view: chatView(c)}
	},
	"steps-forced": func() shot {
		return shot{view: chatView(chatted(turnStarted,
			called("b1", "bash", chat.ActionRun, `{"command":"git push --force origin main"}`),
			ended("b1", chat.Event{Text: words.New("es").Say("pi.blocked.forced"), Failed: true, Blocked: true})))}
	},
	"steps-running": func() shot {
		return shot{view: chatView(chatted(append([]chat.Event{turnStarted}, runningEvents()...)...))}
	},
	"cards-going": func() shot {
		return shot{view: chatView(chatted(append([]chat.Event{turnStarted}, cardEvents()...)...))}
	},
	"cards-ended": func() shot {
		return shot{view: chatView(chatted(append(append([]chat.Event{turnStarted}, cardEvents()...), turnDone)...))}
	},
	"ask-command": func() shot {
		c := permissionFor("bash", `{"command":"go test"}`, chat.Ask{Message: longCommand, Covers: chat.CoversCommand})
		return askedShot(c, AskView{Selected: 2, Number: 1, Total: 3})
	},
	"ask-file": func() shot {
		input := `{"path":"enlace","edits":[{"oldText":"viejo\nrenglón","newText":"nuevo\nrenglón"}]}`
		c := permissionFor("edit", input, chat.Ask{Message: input, Covers: chat.CoversFile, File: "/carpeta/" + strings.Repeat("muy-larga/", 8) + "final.go", Secret: ".env"})
		return askedShot(c, AskView{Selected: 1})
	},
	"ask-why": func() shot {
		c := permissionFor("bash", `{"command":"rm x"}`, chat.Ask{Message: "rm x", Covers: chat.CoversCommand})
		return askedShot(c, AskView{Selected: 4, Writing: true, Text: "porque ese archivo lo genera otra herramienta", Cursor: 7})
	},
	"ask-outside": func() shot {
		const command = "cp dist/app.tar /opt/tienda/app.tar"
		c := permissionFor("bash", `{"command":"`+command+`"}`, chat.Ask{Message: command, Covers: chat.CoversCommand, Risk: chat.RiskOutside})
		return askedShot(c, AskView{Selected: 1})
	},
	"ask-server": func() shot {
		const command = "terraform apply -auto-approve"
		c := permissionFor("bash", `{"command":"`+command+`"}`, chat.Ask{Message: command, Covers: chat.CoversCommand, Risk: chat.RiskServer})
		return askedShot(c, AskView{Selected: 1})
	},
	"ask-review":           func() shot { return reviewShot(nil, false) },
	"ask-review-en":        func() shot { return reviewShot(words.New("en"), false) },
	"ask-review-failed":    func() shot { return reviewShot(nil, true) },
	"ask-review-failed-en": func() shot { return reviewShot(words.New("en"), true) },
	"ask-web":              func() shot { return webShot(nil) },
	"ask-web-en":           func() shot { return webShot(words.New("en")) },
	"steps-web":            func() shot { return webSteps(nil, webEvents()) },
	"steps-web-en":         func() shot { return webSteps(words.New("en"), webEvents()) },
	"steps-web-failed":     func() shot { return webSteps(nil, webFailedEvents()) },
	"steps-web-failed-en":  func() shot { return webSteps(words.New("en"), webFailedEvents()) },
	"ask-select":           func() shot { return askedShot(question(manyOptions()), AskView{Selected: 29, Number: 2, Total: 2}) },
	"ask-own": func() shot {
		c := question(chat.Ask{Kind: chat.AskSelect, Title: "¿Cuál?", Options: []string{"alfa", "beta"}})
		return askedShot(c, AskView{Selected: 3, Writing: true})
	},
	"ask-confirm": func() shot {
		c := question(chat.Ask{Kind: chat.AskConfirm, Title: "¿Seguro?", Message: "No se puede deshacer."})
		return askedShot(c, AskView{Selected: 2})
	},
	"ask-input": func() shot {
		c := question(chat.Ask{Kind: chat.AskInput, Title: "Nombre de la rama", Placeholder: "fix/algo"})
		return askedShot(c, AskView{Text: "fix/envio", Cursor: 3})
	},
	"ask-editor": func() shot {
		c := question(chat.Ask{Kind: chat.AskEditor, Title: "Mensaje del commit", Message: numbered(8, "renglón %d de lo que se pregunta")})
		return askedShot(c, AskView{Text: numbered(6, "renglón %d de la respuesta"), Cursor: 30})
	},
	"menu-models": func() shot {
		v := chatView(talkOf(turnDone))
		v.Menu, v.Hint = modelMenu(2), "una pista dentro de la ventana"
		return shot{view: v}
	},
	"menu-modes": func() shot {
		v := startView()
		v.Menu = modeMenu(es)
		return shot{view: v}
	},
	"menu-filtered": func() shot {
		v := chatView(talkOf(turnDone))
		m := modelMenu(1)
		m.Filter, m.Entries = "un texto de búsqueda bastante largo para el renglón que tiene ", m.Entries[3:6]
		v.Menu = m
		return shot{view: v}
	},
	"menu-empty": func() shot {
		v := chatView(talkOf(turnDone))
		v.Menu = &Menu{Kind: MenuSessions, Title: "Charlas", Search: "su título", Filter: "zzz", Empty: "No hay ninguna."}
		return shot{view: v}
	},
	"menu-plain": func() shot {
		v := chatView(talkOf())
		v.Menu = &Menu{Title: "Cuánto piensa", Note: "en uso", Help: "Enter elegir · Esc volver", Selected: 1,
			Entries: []MenuEntry{{Text: "low"}, {Text: "medium", Current: true}, {Text: "high"}}}
		return shot{view: v}
	},
	"menu-info": func() shot {
		v := chatView(talkOf(turnDone))
		m := &Menu{Title: "Qué hay de nuevo", Info: true, Selected: 2}
		for i := range 30 {
			m.Entries = append(m.Entries, MenuEntry{Text: fmt.Sprintf("novedad %d: algo que cambió y que se cuenta en un renglón que puede no entrar entero", i+1)})
		}
		v.Menu = m
		return shot{view: v}
	},
	"menu-update": func() shot {
		v := chatView(talkOf(turnDone))
		v.Pane = &Page{Words: es, Title: "Versión 2.10.0", Foot: "PgUp · PgDn mover", Lines: strings.Split(numbered(30, "cambio número %d"), "\n")}
		v.Menu = &Menu{Kind: MenuUpdate, Title: "¿Actualizar?", Entries: []MenuEntry{{Text: "Sí, ahora"}, {Text: "Después"}}}
		return shot{view: v}
	},
	"page": func() shot {
		v := chatView(talkOf(turnDone))
		v.Pane = pinnedPage()
		return shot{view: v}
	},
	"page-short": func() shot {
		v := chatView(talkOf(turnDone))
		v.Pane, v.Hint = &Page{Words: es, Title: "Aviso", Lines: []string{"un solo renglón", "", "y otro"}}, "una pista"
		return shot{view: v}
	},
	"memory": func() shot {
		v := chatView(talkOf(turnDone))
		v.Pane = memoryOfProject()
		return shot{view: v}
	},
	"memory-confirm": func() shot {
		v := chatView(talkOf(turnDone))
		m := memoryOfProject()
		m.Confirm, m.Yes = true, true
		v.Pane = m
		return shot{view: v}
	},
	"memory-search": func() shot {
		v := chatView(talkOf(turnDone))
		m := memoryOfProject()
		m.All = m.Sections
		m.Sections = [MemorySections][]MemoryItem{m.Sections[0][:1], nil, nil}
		m.Query, m.Cursor, m.Searching, m.Selected = "centavos ", 9, true, 0
		v.Pane = m
		return shot{view: v}
	},
	"memory-none": func() shot {
		v := chatView(talkOf(turnDone))
		v.Pane = &Memory{Words: es, Query: "zzz", Cursor: 3, Section: MemoryLearnings}
		return shot{view: v}
	},
	"memory-loading": func() shot {
		v := chatView(talkOf(turnDone))
		v.Pane = &Memory{Words: es, Project: "tienda", Loading: true}
		return shot{view: v}
	},
	"memory-failed": func() shot {
		v := startView()
		v.Pane = &Memory{Words: es, Failed: "no se pudo abrir la memoria: la base está en uso por otro programa"}
		return shot{view: v}
	},
	"find": func() shot {
		v := chatView(talkOf(turnDone))
		v.Find = &FindView{Text: "total", Cursor: 5}
		return shot{view: v, prepare: func(p *Painter, v View) {
			v.Find = nil
			p.Paint(v)
			p.FindOpen()
			p.Find("total")
		}}
	},
}

// sizes and looks a shot is drawn at.
var frameSizes = []struct {
	width, height int
	color         string
}{
	{20, 6, "full"}, {40, 9, "full"}, {80, 24, "full"}, {120, 30, "full"}, {150, 44, "full"},
	{20, 6, "none"}, {80, 24, "none"}, {150, 44, "none"},
	{80, 24, "256"},
}

func painterOf(color string) *Painter {
	return &Painter{Words: es, NoColor: color == "none", Color256: color == "256"}
}

func drawShot(t *testing.T, build func() shot, width, height int, color string) []pinned {
	s := newScreen(t, width, height)
	p := painterOf(color)
	sh := build()
	v := sh.view
	p.Words = cmp.Or(sh.words, es)
	v.Words, v.Width, v.Height = p.Words, width, height
	if m, ok := v.Pane.(*Memory); ok {
		m.NoColor = p.NoColor
	}
	if pg, ok := v.Pane.(*Page); ok {
		pg.NoColor = p.NoColor
	}
	if sh.prepare != nil {
		sh.prepare(p, v)
		p.Invalidate()
	}
	return []pinned{seenOn(s, "", p.Paint(v))}
}

// drive is a Painter that goes on drawing on the same screen.
type drive struct {
	s      *screen
	p      *Painter
	v      View
	frames []pinned
}

func (d *drive) paint(step string) {
	d.s.t.Helper()
	if w, h := d.s.Size(); w != d.v.Width || h != d.v.Height {
		d.s.Resize(d.v.Width, d.v.Height)
	}
	d.frames = append(d.frames, seenOn(d.s, step, d.p.Paint(d.v)))
}

func (d *drive) resize(width, height int) {
	d.v.Width, d.v.Height = width, height
	d.paint(fmt.Sprintf("resize %dx%d", width, height))
}

// sequences are what is done on one Painter, screen after screen.
var sequences = map[string]func(d *drive){
	"trimmed": func(d *drive) {
		out := &chat.Output{Total: 412, Read: 9, Shown: []string{"ok   tienda/carrito   0,9 s"}}
		d.v = chatView(chatted(turnStarted, userSaid("corré las pruebas"),
			called("b1", "bash", chat.ActionRun, `{"command":"go test ./..."}`),
			ended("b1", chat.Event{Text: numbered(412, "salida %d"), Output: out}), turnDone))
		d.v.Width, d.v.Height, d.v.Words = 80, 24, es
		d.paint("folded")
		d.p.ToggleLong()
		d.paint("long")
	},
	"located": func(d *drive) {
		places := []chat.Place{
			{Path: "carrito/total.go", Line: 41, What: "func (c *Carrito) Total"},
			{Path: "carrito/envio.go", Line: 12, What: "func Envio"},
			{Path: "carrito/total_test.go", Line: 8, What: "TestTotal"},
			{Path: "carrito/descuento.go", Line: 30, What: "func (c *Carrito) Descuento, que se aplica después del envío y antes de los impuestos de cada país"},
			{Path: "web/carrito.ts", Line: 7, What: "uso"},
		}
		d.v = chatView(chatted(turnStarted, userSaid("corregí el total"),
			called("l1", "nxy_locate", chat.ActionLocate, `{"query":"dónde se calcula el total"}`),
			ended("l1", chat.Event{Count: ptr(5), Places: places}), turnDone))
		d.v.Width, d.v.Height, d.v.Words = 80, 24, es
		d.paint("folded")
		d.p.ToggleLong()
		d.paint("long")
	},
	"scroll": func(d *drive) {
		c := talkOf(append(stepEvents(), turnDone)...)
		d.v = chatView(c)
		d.v.Width, d.v.Height, d.v.Words = 80, 24, es
		d.paint("end")
		d.p.Scroll(-10)
		d.paint("up 10")
		c.ApplyAt(turnStarted, pinnedNow)
		c.ApplyAt(userSaid("otra cosa"), pinnedNow)
		c.ApplyAt(answerSaid("9.0", "una respuesta nueva\n\ny su segundo párrafo"), pinnedNow)
		d.v.Chat = c
		d.paint("new below")
		d.p.Jump(-1)
		d.paint("jump back")
		d.p.Jump(-1)
		d.paint("jump back again")
		d.p.Jump(1)
		d.paint("jump on")
		d.p.Scroll(-1000)
		d.paint("top")
		d.p.Scroll(3)
		d.paint("down 3")
		d.p.Bottom()
		d.paint("bottom")
		d.paint("unchanged")
		d.p.Invalidate()
		d.paint("invalidated")
	},
	"fold": func(d *drive) {
		d.v = chatView(chatted(append(append(append([]chat.Event{turnStarted, userSaid("x"), {Type: chat.Thinking, ID: "1.0", Text: numbered(8, "pienso %d")}},
			stepEvents()...), cardEvents()...), turnDone)...))
		d.v.Width, d.v.Height, d.v.Words = 90, 40, es
		d.paint("folded")
		d.p.ToggleLong()
		d.paint("long")
		d.p.Scroll(-30)
		d.paint("long, up")
		d.p.ToggleLong()
		d.paint("folded again")
		d.p.Bottom()
		d.p.ToggleThought()
		d.p.Scroll(-1000)
		d.paint("thought, top")
		d.p.ToggleThought()
		d.p.Unfold(2)
		d.paint("one opened")
		d.p.Scroll(1000)
		d.paint("end")
	},
	"resize": func(d *drive) {
		d.v = chatView(talkOf(append(cardEvents(), runningEvents()...)...))
		d.v.Text, d.v.Cursor, d.v.Words = "un borrador", 11, es
		d.v.Width, d.v.Height = 150, 44
		d.paint("150x44")
		d.p.Scroll(-12)
		d.paint("up")
		d.resize(80, 24)
		d.resize(40, 9)
		d.resize(20, 6)
		d.resize(120, 30)
		d.p.Bottom()
		d.resize(150, 44)
	},
	"streaming": func(d *drive) {
		c := chatted(turnStarted, userSaid("contá"))
		d.v = View{Words: es, Chat: c, Width: 60, Height: 16, Now: pinnedNow, Animate: true}
		d.paint("started")
		for i, delta := range []string{"Uno **fuer", "te**\n\n```go\nfunc ", "a() {}\n```\n", "| a | b |\n|---|---|\n| 1 | 2 |\n", "\n- y una lista larga que sigue y sigue hasta pasar de renglón\n", numbered(12, "renglón %d")} {
			c.ApplyAt(chat.Event{Type: chat.Text, ID: "1.0", Delta: delta}, pinnedNow)
			d.v.Chat, d.v.Now = c, pinnedNow.Add(time.Duration(i+1)*300*time.Millisecond)
			d.paint(fmt.Sprintf("delta %d", i+1))
		}
		c.ApplyAt(turnDone, d.v.Now)
		d.v.Chat = c
		d.paint("done")
	},
	"ask": func(d *drive) {
		c := permissionFor("bash", `{"command":"largo"}`, chat.Ask{Message: numbered(40, "paso %d"), Covers: chat.CoversCommand})
		d.v = chatView(c)
		d.v.Width, d.v.Height, d.v.Words, d.v.Ask = 80, 24, es, &AskView{ID: "q", Selected: 1}
		d.paint("asked")
		d.p.ScrollAsk(3, 0)
		d.paint("3 rows down")
		d.p.ScrollAsk(0, 1)
		d.paint("a page down")
		d.p.ScrollAsk(100, 0)
		d.paint("its end")
		d.v.Ask = &AskView{ID: "q", Selected: 4}
		d.paint("the last option")
		d.resize(150, 44)
		d.p.ScrollAsk(-100, 0)
		d.paint("its start")
		c.ApplyAt(chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(true), Always: true}}, pinnedNow)
		d.v.Chat, d.v.Ask = c, nil
		d.paint("answered")
	},
	"window": func(d *drive) {
		d.v = chatView(talkOf(turnDone))
		d.v.Width, d.v.Height, d.v.Words = 120, 30, es
		d.paint("chat")
		for _, selected := range []int{0, 3, 12, 22} {
			d.v.Menu = modelMenu(selected)
			d.paint(fmt.Sprintf("models, %d", selected))
		}
		d.v.Menu = nil
		m := memoryOfProject()
		d.v.Pane = m
		for _, selected := range []int{0, 14, 10, 1} {
			m.Selected = selected
			d.paint(fmt.Sprintf("memory, %d", selected))
		}
		m.Section, m.Selected = MemoryGlobal, 0
		d.paint("memory, global")
		page := pinnedPage()
		d.v.Pane = page
		d.paint("page")
		page.Scroll(5)
		d.paint("page down")
		page.Scroll(100)
		d.resize(80, 24)
		d.resize(40, 9)
		d.v.Pane = nil
		d.paint("closed")
	},
	"find": func(d *drive) {
		d.v = chatView(talkOf(append(stepEvents(), turnDone)...))
		d.v.Width, d.v.Height, d.v.Words = 80, 24, es
		d.paint("chat")
		d.p.FindOpen()
		d.v.Find = &FindView{}
		d.paint("open")
		d.p.Find("envio")
		d.v.Find = &FindView{Text: "envio", Cursor: 5}
		d.paint("the last one")
		for i := range 4 {
			d.p.FindStep(-1)
			d.paint(fmt.Sprintf("back %d", i+1))
		}
		d.p.FindStep(1)
		d.paint("on")
		d.p.Find("zzz")
		d.v.Find = &FindView{Text: "zzz", Cursor: 3}
		d.paint("none")
		d.p.FindClose()
		d.v.Find = nil
		d.paint("closed")
	},
	"mark": func(d *drive) {
		d.v = chatView(talkOf(turnDone))
		d.v.Width, d.v.Height, d.v.Words = 80, 24, es
		d.paint("chat")
		d.p.Press(6, 5)
		d.p.Drag(30, 9)
		d.paint("marked")
		copied := d.p.Release(30, 9)
		d.paint("released")
		d.frames[len(d.frames)-1].Said = copied
	},
}

// closes are conversations as they are left in the terminal.
var closes = map[string]func() chat.Chat{
	"talk": func() chat.Chat { return talkOf(append(stepEvents(), turnDone)...) },
	"cards": func() chat.Chat {
		return chatted(append(append([]chat.Event{turnStarted}, cardEvents()...), turnDone)...)
	},
	"failed": func() chat.Chat { return shots["chat-status"]().view.Chat },
}

// planShot is a conversation with a plan that has used so much of each window.
func planShot(fiveHours, week int) shot {
	today, monday := time.Date(2026, 5, 20, 18, 40, 0, 0, time.Local), time.Date(2026, 5, 25, 9, 0, 0, 0, time.Local)
	events := []chat.Event{turnStarted, userSaid("corregí el total"), answerSaid("a", "Listo. El total ya multiplica por la cantidad."), turnDone,
		{Type: chat.Limits, Limits: &chat.PlanLimits{Provider: "claude-bridge", Windows: []chat.LimitWindow{
			{Window: chat.WindowFiveHours, Percent: &fiveHours, Resets: &today},
			{Window: chat.WindowWeek, Percent: &week, Resets: &monday},
		}}}}
	if fiveHours >= chat.NearLimit {
		events = append(events, chat.Event{Type: chat.Notice, Level: "warning", Text: es.Say("pi.limit.near",
			"percent", fiveHours, "window", es.Say("pi.limit.window.five_hour"), "when", es.At(pinnedNow, today))})
	}
	v := chatView(chatted(events...))
	v.Chat.Model, v.Chat.Effort, v.Title = "claude-bridge/claude-opus", "high", "Corrige el total"
	return shot{view: v}
}

// frameCases are all that is pinned, by name.
func frameCases() map[string]func(t *testing.T) []pinned {
	out := map[string]func(t *testing.T) []pinned{}
	for name, build := range shots {
		for _, z := range frameSizes {
			out[fmt.Sprintf("%s/%dx%d/%s", name, z.width, z.height, z.color)] = func(t *testing.T) []pinned {
				return drawShot(t, build, z.width, z.height, z.color)
			}
		}
	}
	// /config has its own sizes
	for name, search := range map[string]string{"settings": "", "settings-search": "cua"} {
		build := func() shot {
			v := chatView(talkOf(turnDone))
			pane := pinnedSettings()
			pane.Query, pane.Cursor = search, len(search)
			v.Pane = pane
			return shot{view: v}
		}
		for _, z := range []struct {
			width, height int
			color         string
		}{{130, 40, "full"}, {80, 24, "full"}, {80, 24, "none"}} {
			out[fmt.Sprintf("%s/%dx%d/%s", name, z.width, z.height, z.color)] = func(t *testing.T) []pinned {
				return drawShot(t, build, z.width, z.height, z.color)
			}
		}
	}
	// the limits of the plan, far from them and close to one
	for name, percents := range map[string][2]int{"plan": {31, 42}, "plan-near": {91, 55}} {
		for _, color := range []string{"full", "none"} {
			out[name+"/150x44/"+color] = func(t *testing.T) []pinned {
				return drawShot(t, func() shot { return planShot(percents[0], percents[1]) }, 150, 44, color)
			}
		}
	}
	// the spend of who pays by use, told by the provider or estimated
	for name, of := range map[string]struct {
		model        string
		cost         float64
		input, cache int
		estimated    bool
	}{
		"spend":           {"anthropic/claude-opus", 0.75, 140, 860, false},
		"spend-estimated": {"openrouter/anthropic/claude-opus", 0.41, 390, 610, true},
	} {
		build := func() shot {
			v := chatView(chatted(turnStarted, userSaid("corregí el total"), answerSaid("a", "Listo. El total ya multiplica por la cantidad."),
				chat.Event{Type: chat.Usage, Usage: &chat.Spend{Input: ptr(of.input), Output: ptr(50), CacheRead: ptr(of.cache),
					CacheWrite: ptr(0), Cost: ptr(of.cost), Estimated: of.estimated}}, turnDone))
			v.Chat.Model, v.Chat.Effort, v.Title = of.model, "high", "Corrige el total"
			v.Chat.Context = &chat.ContextUse{Used: ptr(48000), Window: ptr(200000), Limit: ptr(184000)}
			return shot{view: v}
		}
		for _, color := range []string{"full", "none"} {
			out[name+"/150x44/"+color] = func(t *testing.T) []pinned {
				return drawShot(t, build, 150, 44, color)
			}
		}
	}
	for name, run := range sequences {
		for _, color := range []string{"full", "none"} {
			out["sequence/"+name+"/"+color] = func(t *testing.T) []pinned {
				d := &drive{s: newScreen(t, 80, 24), p: painterOf(color)}
				run(d)
				return d.frames
			}
		}
	}
	for name, build := range closes {
		for _, z := range frameSizes {
			if z.height == 44 || z.width == 120 {
				continue
			}
			out[fmt.Sprintf("close/%s/%d/%s", name, z.width, z.color)] = func(t *testing.T) []pinned {
				s := newScreen(t, z.width, 1000)
				raw := painterOf(z.color).Close(build(), z.width)
				s.write(raw)
				return []pinned{{Screen: strings.TrimRight(s.History()+"\n"+s.Text(), "\n "), Cursor: "none", Sum: sum(raw)}}
			}
		}
	}
	return out
}

// TestFrames: every screen is as it was pinned. The golden file is not to be
// written again to make a change of the drawing pass.
func TestFrames(t *testing.T) {
	cases := frameCases()
	golden := goldentest.Load(t, "render")
	var kept []string
	for _, c := range golden {
		kept = append(kept, c.Name)
	}
	var names []string
	for name := range cases {
		names = append(names, name)
	}
	slices.Sort(names)
	if !slices.Equal(kept, names) {
		t.Fatalf("the golden file has %d cases and there are %d", len(kept), len(names))
	}
	for _, c := range golden {
		t.Run(c.Name, func(t *testing.T) {
			goldentest.Check(t, c, map[string]any{"frames": cases[c.Name](t)})
		})
	}
}
