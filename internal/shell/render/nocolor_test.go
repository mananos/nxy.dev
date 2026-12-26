package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestNoColor: without colors, the plate, the step that runs, what was taken off
// and added, the option marked and the level chosen are told by their text.
func TestNoColor(t *testing.T) {
	const width, height = 150, 44
	paint := func(t *testing.T, v View) string {
		t.Helper()
		v.Words, v.Width, v.Height, v.Project = es, width, height, "nxy"
		s := newScreen(t, width, height)
		s.write((&Painter{Words: es, NoColor: true}).Paint(v))
		for y := range height {
			for x := range width {
				if st := s.Cell(y, x).Style; st.Fg != 0 || st.Bg != 0 {
					t.Fatalf("color at %d,%d in row %q", y, x, s.Row(y))
				}
			}
		}
		return s.text()
	}

	var c chat.Chat
	apply(&c, chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.User, Text: "hola"},
		chat.Event{Type: chat.ToolStarted, ID: "e", Tool: "edit", Action: chat.ActionEdit, Input: json.RawMessage(`{"path":"a.go"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "e", Lines: &chat.Lines{Added: 1, Removed: 1}, Changes: []chat.Change{
			{Sign: chat.ChangeRemoved, Number: 3, Text: "viejo()"},
			{Sign: chat.ChangeAdded, Number: 3, Text: "nuevo()"},
		}},
		chat.Event{Type: chat.ToolStarted, ID: "r", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"go build"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "r"},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"go test"}`)})

	t.Run("running", func(t *testing.T) {
		got := paint(t, View{Chat: c})
		mustContain(t, got, " nxy ", "3 -  viejo()", "3 +  nuevo()", "Corrió  go build", "▌ Corre   go test", "+1 -1")
		if strings.Contains(got, "▌ Corrió") || strings.Contains(got, "Te pide permiso") {
			t.Errorf("what ended looks as what runs:\n%s", got)
		}
	})

	t.Run("waiting", func(t *testing.T) {
		asked := c
		asked.Items = append([]chat.Item(nil), c.Items...)
		apply(&asked, chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "go test", Tool: "t", Covers: chat.CoversCommand}})
		got := paint(t, View{Chat: asked, Ask: &AskView{ID: "q", Selected: 2}})
		mustContain(t, got, " Te pide permiso ", "  Sí, esta vez", "› Sí, siempre este comando")
	})

	t.Run("menu", func(t *testing.T) {
		got := paint(t, View{Menu: &Menu{Kind: MenuModel, Title: "Elegí", Note: "en uso", Selected: 1, Entries: []MenuEntry{
			{Text: "uno", Current: true, Level: -1},
			{Text: "dos", Levels: []string{"off", "low", "high"}, Level: 2},
		}}})
		mustContain(t, got, " Elegí ", "  uno", "✓ en uso", "› dos", "‹ high ›")
	})
}
