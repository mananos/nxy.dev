package render

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

func TestCard(t *testing.T) {
	const width = 60
	// edited is a conversation with one edit that ended.
	edited := func(lines *chat.Lines, changes []chat.Change) chat.Chat {
		var c chat.Chat
		apply(&c, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "edit", Action: chat.ActionEdit, Input: json.RawMessage(`{"path":"a.go"}`)},
			chat.Event{Type: chat.ToolEnded, ID: "t", Lines: lines, Changes: changes})
		return c
	}
	draw := func(c chat.Chat, noColor bool) (*screen, string) {
		s := newScreen(t, width, 100)
		s.write((&Painter{Words: es, NoColor: noColor}).Paint(View{Words: es, Chat: c, Width: width, Height: 100}))
		out, _, _ := strings.Cut(s.text(), "\n\n╭─ nxy")
		return s, strings.Trim(out, "\n")
	}
	rowOf := func(out, has string) int {
		t.Helper()
		for i, r := range strings.Split(out, "\n") {
			if strings.Contains(r, has) {
				return i + 1 // under the margin
			}
		}
		t.Fatalf("no row with %q in:\n%s", has, out)
		return 0
	}
	edit := []chat.Change{
		{Sign: chat.ChangeKept, Number: 31, Text: "func total() int {"},
		{Sign: chat.ChangeRemoved, Number: 32, Text: "\treturn sub()"},
		{Sign: chat.ChangeAdded, Number: 32, Text: "\treturn sub() + send()"},
		{Sign: chat.ChangeCut},
		{Sign: chat.ChangeAdded, Number: 140, Text: "// fin"},
	}

	t.Run("an edit", func(t *testing.T) {
		c := edited(&chat.Lines{Added: 2, Removed: 1}, edit)
		s, out := draw(c, false)
		rows := strings.Split(out, "\n")
		if len(rows) != 7 {
			t.Fatalf("rows:\n%s", out)
		}
		mustContain(t, rows[0], "Editó", "a.go", "+2 -1")
		for i, want := range []string{
			" 31    func total() int {", " 32 -      return sub()", " 32 +      return sub() + send()", "…", "140 +  // fin",
		} {
			mustContain(t, rows[i+1], want)
		}
		// behind a row goes to its end, one color for what is taken and another
		// for what is added
		removed, added := rowOf(out, "32 -"), rowOf(out, "32 +")
		at := func(row, col int) canvas.Style { return s.Cell(row, col).Style }
		if at(removed, width-4).Bg == 0 || at(added, width-4).Bg == 0 || at(removed, width-4).Bg == at(added, width-4).Bg {
			t.Errorf("behind: %+v, %+v", at(removed, width-4), at(added, width-4))
		}
		// key words and names have their own color
		colorOf := func(row int, word string) canvas.Color {
			before, _, ok := strings.Cut(s.Row(row), word)
			if !ok {
				t.Fatalf("no %q in %q", word, s.Row(row))
			}
			return at(row, Width(before)).Fg
		}
		if got := colorOf(added, "return"); got != canvas.Keyword {
			t.Errorf("key word: %v", got)
		}
		if got := colorOf(added, "send"); got != canvas.Name {
			t.Errorf("name: %v", got)
		}
	})

	t.Run("the same edit with its turn going on and ended", func(t *testing.T) {
		c := edited(&chat.Lines{Added: 2, Removed: 1}, edit)
		_, going := draw(c, false)
		mustContain(t, going, "func total", "140 +  // fin")
		apply(&c, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		_, ended := draw(c, false)
		mustContain(t, ended, "Editó", "+2 -1", "32 -", "32 +", "140 +  // fin")
		if strings.Contains(ended, "func total") || strings.Contains(ended, "…") {
			t.Errorf("got:\n%s", ended)
		}
	})

	t.Run("a new file", func(t *testing.T) {
		_, out := draw(edited(&chat.Lines{Added: 2}, []chat.Change{
			{Sign: chat.ChangeAdded, Number: 1, Text: "uno"}, {Sign: chat.ChangeAdded, Number: 2, Text: "dos \x1b[2J" + strings.Repeat("x", 100)},
		}), false)
		mustContain(t, out, "+2 -0", "1 +  uno", "2 +  dos xxx", "…")
		if rows := strings.Split(out, "\n"); len(rows) != 4 {
			t.Errorf("a long line takes one row:\n%s", out)
		}
	})

	t.Run("a long one says how many are left", func(t *testing.T) {
		var changes []chat.Change
		for i := range 50 {
			changes = append(changes, chat.Change{Sign: chat.ChangeAdded, Number: i + 1, Text: "l" + strconv.Itoa(i+1)})
		}
		_, out := draw(edited(&chat.Lines{Added: 300}, changes), false)
		mustContain(t, out, "l20", "… 280 líneas cambiadas más")
		if strings.Contains(out, "l21") {
			t.Errorf("too long:\n%s", out)
		}
	})

	t.Run("a long one with a single one left shows it", func(t *testing.T) {
		var changes []chat.Change
		for i := range cardRows + 1 {
			changes = append(changes, chat.Change{Sign: chat.ChangeAdded, Number: i + 1, Text: "l" + strconv.Itoa(i+1)})
		}
		_, out := draw(edited(&chat.Lines{Added: cardRows + 1}, changes), false)
		mustContain(t, out, "l"+strconv.Itoa(cardRows+1))
		if strings.Contains(out, "…") {
			t.Errorf("got:\n%s", out)
		}
	})

	t.Run("without colors", func(t *testing.T) {
		s, out := draw(edited(&chat.Lines{Added: 2, Removed: 1}, edit), true)
		mustContain(t, out, "32 -", "32 +", "+2 -1")
		for row := range strings.Split(out, "\n") {
			for col := range width {
				if st := s.Cell(row, col).Style; st.Fg != 0 || st.Bg != 0 {
					t.Fatalf("color at %d,%d:\n%s", row, col, out)
				}
			}
		}
	})

	t.Run("an old chat without the lines shows only the row", func(t *testing.T) {
		_, out := draw(edited(&chat.Lines{Added: 2, Removed: 1}, nil), false)
		if strings.Contains(out, "\n") || !strings.Contains(out, "Editó   a.go") || !strings.Contains(out, "+2 -1") {
			t.Errorf("got:\n%s", out)
		}
	})

	t.Run("edits with a card are not joined", func(t *testing.T) {
		c := edited(&chat.Lines{Added: 1}, edit[4:])
		apply(&c, chat.Event{Type: chat.ToolStarted, ID: "u", Tool: "edit", Action: chat.ActionEdit, Input: json.RawMessage(`{"path":"b.go"}`)},
			chat.Event{Type: chat.ToolEnded, ID: "u", Lines: &chat.Lines{Added: 1}, Changes: edit[4:]})
		if _, out := draw(c, false); strings.Count(out, "Editó") != 2 || strings.Count(out, "// fin") != 2 {
			t.Errorf("got:\n%s", out)
		}
	})

	t.Run("they are saved and read", func(t *testing.T) {
		b, err := json.Marshal(chat.Event{Type: chat.ToolEnded, Changes: edit})
		if err != nil {
			t.Fatal(err)
		}
		var e chat.Event
		if err := json.Unmarshal(b, &e); err != nil || len(e.Changes) != len(edit) || e.Changes[1] != edit[1] {
			t.Errorf("%s: %+v, %v", b, e.Changes, err)
		}
	})
}
