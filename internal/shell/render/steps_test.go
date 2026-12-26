package render

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestSteps(t *testing.T) {
	const width = 60
	en := words.New("en")
	began := time.Date(2026, 1, 2, 10, 42, 0, 0, time.Local)
	after := func(d time.Duration) time.Time { return began.Add(d) }

	start := func(id string, action chat.Action, tool, input string) chat.Event {
		return chat.Event{Type: chat.ToolStarted, ID: id, Tool: tool, Action: action, Input: json.RawMessage(input)}
	}
	// run applies a call that started at from and ended at to.
	run := func(c *chat.Chat, from, to time.Duration, s chat.Event, end chat.Event) {
		c.ApplyAt(s, after(from))
		end.Type, end.ID = chat.ToolEnded, s.ID
		c.ApplyAt(end, after(to))
	}
	turn := func() chat.Chat {
		var c chat.Chat
		c.Apply(chat.Event{Type: chat.TurnStarted})
		return c
	}
	draw := func(w *words.Words, c chat.Chat, now time.Time) string {
		s := newScreen(t, width, 100)
		s.write((&Painter{Words: w}).Paint(View{Words: w, Chat: c, Width: width, Height: 100, Now: now}))
		out, _, _ := strings.Cut(s.text(), "\n\n╭─ nxy")
		return unmargined(strings.Trim(out, "\n"))
	}
	// sides is a row with right at its end.
	sides := func(left, right string) string {
		// the column has the margin of the screen, and then that of the
		// conversation, which a row with its bar does not have
		room := width - 6
		if strings.HasPrefix(left, "▌") {
			room = width - 4
		}
		return left + strings.Repeat(" ", room-Width(left)-Width(right)) + right
	}
	exactly := func(t *testing.T, got string, rows ...string) {
		t.Helper()
		want := strings.Join(rows, "\n")
		if got = strings.TrimRight(got, "\n"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	}

	t.Run("each verb in both languages", func(t *testing.T) {
		for _, c := range []struct {
			action             chat.Action
			tool, input        string
			count              *int
			lines              *chat.Lines
			esPast, enPast     string
			esPresent          string
			enPresent, what    string
			esResult, enResult string
		}{
			{chat.ActionRead, "read", `{"path":"a.go"}`, ptr(84), nil, "Miró    ", "Read       ", "Mira    ", "Reading    ", "a.go",
				"84 líneas   0,4 s", "84 lines   0.4 s"},
			{chat.ActionSearch, "grep", `{"pattern":"x","path":"src"}`, ptr(1), nil, "Buscó   ", "Searched   ", "Busca   ", "Searching  ", "\"x\" en src",
				"1 resultado   0,4 s", "1 result   0.4 s"},
			{chat.ActionEdit, "edit", `{"path":"a.go"}`, nil, &chat.Lines{Added: 5, Removed: 1}, "Editó   ", "Edited     ", "Edita   ", "Editing    ", "a.go",
				"+5 -1   0,4 s", "+5 -1   0.4 s"},
			{chat.ActionRun, "bash", `{"command":"go test"}`, nil, nil, "Corrió  ", "Ran        ", "Corre   ", "Running    ", "go test",
				"0,4 s", "0.4 s"},
			{chat.ActionNote, "nxy_learn", `{"text":"la cola se vacia"}`, nil, nil, "Anotó   ", "Noted      ", "Anota   ", "Noting     ", "la cola se vacia",
				"0,4 s", "0.4 s"},
		} {
			done := turn()
			run(&done, 0, 400*time.Millisecond, start("t", c.action, c.tool, c.input), chat.Event{Count: c.count, Lines: c.lines})
			exactly(t, draw(es, done, time.Time{}), sides(c.esPast+c.what, c.esResult))
			enWhat := strings.Replace(c.what, " en ", " in ", 1)
			exactly(t, draw(en, done, time.Time{}), sides(c.enPast+enWhat, c.enResult))

			going := turn()
			going.ApplyAt(start("t", c.action, c.tool, c.input), began)
			exactly(t, draw(es, going, after(6*time.Second)), sides("▌ "+c.esPresent+c.what, "6 s"))
			exactly(t, draw(en, going, after(72*time.Second)), sides("▌ "+c.enPresent+enWhat, "1m 12s"))
		}
	})

	t.Run("counts and durations", func(t *testing.T) {
		for d, want := range map[time.Duration]string{
			100 * time.Millisecond: "0,1 s", 12 * time.Second: "12 s", 60 * time.Second: "1m 0s",
		} {
			c := turn()
			run(&c, 0, d, start("t", chat.ActionRun, "bash", `{"command":"ls"}`), chat.Event{})
			exactly(t, draw(es, c, time.Time{}), sides("Corrió  ls", want))
		}
		c := turn()
		run(&c, 0, time.Second, start("t", chat.ActionSearch, "grep", `{"pattern":"x"}`), chat.Event{Count: ptr(0)})
		exactly(t, draw(es, c, time.Time{}), sides("Buscó   \"x\"", "0 resultados   1,0 s"))
	})

	t.Run("notes and searches of the memory", func(t *testing.T) {
		c := turn()
		run(&c, 0, time.Second, start("t", chat.ActionSearch, "nxy_recall", `{"query":"montos"}`), chat.Event{})
		exactly(t, draw(es, c, time.Time{}), sides(`Buscó   "montos"`, "1,0 s"))

		// what was saved says nothing more than what was noted
		c = turn()
		run(&c, 0, time.Second, start("t", chat.ActionNote, "nxy_learn", `{"text":"la cola"}`), chat.Event{Text: "Guardado como A7."})
		exactly(t, draw(es, c, time.Time{}), sides("Anotó   la cola", "1,0 s"))

		// what was not saved is not told as noted, and says why
		c = turn()
		run(&c, 0, time.Second, start("t", chat.ActionNote, "nxy_rule", `{"text":"en centavos","question":"montos?"}`),
			chat.Event{Failed: true, Text: "La persona no aprobó la regla"})
		got := draw(es, c, time.Time{})
		for _, want := range []string{"Anota   en centavos × no se guardó", "La persona no aprobó la regla"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q is not in:\n%s", want, got)
			}
		}
		if strings.Contains(got, "Anotó") || strings.Contains(got, "montos?") {
			t.Errorf("got:\n%s", got)
		}
	})

	t.Run("nothing is said of what is not known", func(t *testing.T) {
		c := turn()
		apply(&c, start("t", chat.ActionRead, "read", `{"path":"a.go"}`), chat.Event{Type: chat.ToolEnded, ID: "t"})
		exactly(t, draw(es, c, after(time.Hour)), "Miró    a.go")
		c = turn()
		apply(&c, start("t", chat.ActionRun, "bash", `{"command":"ls"}`))
		exactly(t, draw(es, c, after(time.Hour)), "▌ Corre   ls")
	})

	t.Run("those in a row of the same kind are joined", func(t *testing.T) {
		c := turn()
		run(&c, 0, 300*time.Millisecond, start("1", chat.ActionRead, "read", `{"path":"a.go"}`), chat.Event{Count: ptr(3)})
		apply(&c, chat.Event{Type: chat.Thinking, ID: "1.0", Text: "a ver"})
		run(&c, 0, 100*time.Millisecond, start("2", chat.ActionRead, "read", `{"path":"b.go"}`), chat.Event{Count: ptr(4)})
		// what it thought is seen, so it parts them
		exactly(t, draw(es, c, time.Time{}),
			sides("Miró    a.go", "3 líneas   0,3 s"), "", "Lo que pensó · Ctrl+T para leerlo", "", sides("Miró    b.go", "4 líneas   0,1 s"))
		c = turn()
		run(&c, 0, 300*time.Millisecond, start("1", chat.ActionRead, "read", `{"path":"a.go"}`), chat.Event{Count: ptr(3)})
		run(&c, 0, 100*time.Millisecond, start("2", chat.ActionRead, "read", `{"path":"b.go"}`), chat.Event{Count: ptr(4)})
		exactly(t, draw(es, c, time.Time{}), sides("Miró    a.go  b.go", "0,4 s"))
		run(&c, 0, 200*time.Millisecond, start("3", chat.ActionSearch, "grep", `{"pattern":"x"}`), chat.Event{Count: ptr(4)})
		run(&c, 0, 100*time.Millisecond, start("4", chat.ActionSearch, "grep", `{"pattern":"y"}`), chat.Event{Count: ptr(2)})
		run(&c, 0, time.Second, start("5", chat.ActionRun, "bash", `{"command":"cd a"}`), chat.Event{})
		run(&c, 0, time.Second, start("6", chat.ActionRun, "bash", `{"command":"cd b"}`), chat.Event{})
		exactly(t, draw(es, c, time.Time{}),
			sides("Miró    a.go  b.go", "0,4 s"),
			sides("Buscó   \"x\"", "4 resultados   0,2 s"),
			sides("        \"y\"", "2 resultados   0,1 s"),
			"",
			sides("Corrió  cd a", "1,0 s"),
			sides("        cd b", "1,0 s"))

		// a search with something found is by itself, and one without joins
		c = turn()
		run(&c, 0, time.Second, start("1", chat.ActionSearch, "grep", `{"pattern":"x"}`), chat.Event{Count: ptr(0), Text: "No matches found"})
		run(&c, 0, time.Second, start("2", chat.ActionSearch, "grep", `{"pattern":"y"}`), chat.Event{Count: ptr(0)})
		run(&c, 0, time.Second, start("3", chat.ActionSearch, "grep", `{"pattern":"z"}`), chat.Event{Count: ptr(1), Text: "a.go:1: z"})
		run(&c, 0, time.Second, start("4", chat.ActionSearch, "grep", `{"pattern":"w"}`), chat.Event{Count: ptr(0)})
		exactly(t, draw(es, c, time.Time{}),
			sides("Buscó   \"x\"", "0 resultados   1,0 s"),
			sides("        \"y\"", "0 resultados   1,0 s"),
			"",
			sides("Buscó   \"z\"", "1 resultado   1,0 s"),
			"  a.go:1: z",
			"",
			sides("Buscó   \"w\"", "0 resultados   1,0 s"))

		// one that says something of its own, or did not end well, is by itself
		c = turn()
		run(&c, 0, time.Second, start("1", chat.ActionRun, "bash", `{"command":"a"}`), chat.Event{Text: "uno"})
		run(&c, 0, time.Second, start("2", chat.ActionRun, "bash", `{"command":"b"}`), chat.Event{})
		run(&c, 0, time.Second, start("3", chat.ActionRun, "bash", `{"command":"c"}`), chat.Event{Failed: true})
		if got := draw(es, c, time.Time{}); strings.Count(got, "Corrió") != 3 {
			t.Errorf("joined what is not to be:\n%s", got)
		}

		// what is said between them parts them
		c = turn()
		run(&c, 0, time.Second, start("1", chat.ActionRead, "read", `{"path":"a"}`), chat.Event{})
		apply(&c, chat.Event{Type: chat.Text, ID: "1.0", Text: "sigo"})
		run(&c, 0, time.Second, start("2", chat.ActionRead, "read", `{"path":"b"}`), chat.Event{})
		if got := draw(es, c, time.Time{}); strings.Count(got, "Miró") != 2 {
			t.Errorf("joined across a text:\n%s", got)
		}
	})

	t.Run("they are joined as they end", func(t *testing.T) {
		c := turn()
		p := &Painter{Words: es}
		s := newScreen(t, width, 100)
		paint := func() {
			s.write(p.Paint(View{Words: es, Chat: c, Width: width, Height: 100}))
		}
		apply(&c, start("1", chat.ActionRead, "read", `{"path":"a"}`), start("2", chat.ActionRead, "read", `{"path":"b"}`),
			chat.Event{Type: chat.ToolEnded, ID: "2"})
		paint()
		mustContain(t, s.text(), "▌ Mira    a", "Miró    b")
		apply(&c, chat.Event{Type: chat.ToolEnded, ID: "1"})
		paint()
		mustContain(t, s.text(), "Miró    a  b")
		if strings.Count(s.text(), "Miró") != 1 {
			t.Errorf("twice:\n%s", s.text())
		}
		apply(&c, start("3", chat.ActionRead, "read", `{"path":"c"}`), chat.Event{Type: chat.ToolEnded, ID: "3"})
		paint()
		mustContain(t, s.text(), "Miró    a  b  c")
	})

	t.Run("what is running shows the end of its output", func(t *testing.T) {
		c := turn()
		c.ApplyAt(start("t", chat.ActionRun, "bash", `{"command":"go test"}`), began)
		c.Apply(chat.Event{Type: chat.ToolOutput, ID: "t", Text: "1\n2\n3\n4\n5\n6\n7"})
		exactly(t, draw(es, c, after(6*time.Second)),
			sides("▌ Corre   go test", "6 s"), "▌         … 4 líneas antes · Ctrl+O",
			"▌         5", "▌         6", "▌         7")
		// lit: in yellow, and without color still told apart
		for noColor, want := range map[bool]string{false: "\x1b[1;38;2;253;191;1m▌", true: "\x1b[1m▌ Corre"} {
			got := (&Painter{Words: es, NoColor: noColor}).Paint(View{Words: es, Chat: c, Width: width, Height: 100})
			mustContain(t, got, want)
		}
		// done, it is a row like any other
		c.ApplyAt(chat.Event{Type: chat.ToolEnded, ID: "t"}, after(7*time.Second))
		got := draw(es, c, after(time.Hour))
		if strings.Contains(got, "▌") || !strings.Contains(got, "Corrió  go test") {
			t.Errorf("still lit:\n%s", got)
		}
	})

	t.Run("each way of not ending well", func(t *testing.T) {
		tool := start("t", chat.ActionRun, "bash", `{"command":"rm a"}`)
		ask := chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Tool: "t"}}
		failed, blocked, denied, cancelled, waiting := turn(), turn(), turn(), turn(), turn()
		apply(&failed, tool, chat.Event{Type: chat.ToolEnded, ID: "t", Failed: true})
		apply(&blocked, tool, chat.Event{Type: chat.ToolEnded, ID: "t", Failed: true, Blocked: true})
		apply(&denied, tool, ask, chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(false)}})
		apply(&cancelled, tool, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		apply(&waiting, tool, ask)
		for _, c := range []struct {
			chat   chat.Chat
			es, en string
		}{
			{failed, "Corrió  rm a × falló", "Ran        rm a × failed"},
			{blocked, "Corrió  rm a × bloqueada", "Ran        rm a × blocked"},
			{denied, "Corrió  rm a × no lo permitiste", "Ran        rm a × you did not allow it"},
			{cancelled, "Corrió  rm a cancelada", "Ran        rm a cancelled"},
			{waiting, "Corre   rm a …", "Running    rm a …"},
		} {
			for w, want := range map[*words.Words]string{es: c.es, en: c.en} {
				got := draw(w, c.chat, after(time.Hour))
				if !strings.Contains(got, want) || strings.Contains(got, "▌") {
					t.Errorf("want %q in:\n%s", want, got)
				}
			}
		}
	})

	t.Run("another tool goes by its name", func(t *testing.T) {
		c := turn()
		run(&c, 0, time.Second, start("t", "", "web_fetch", `{"path":"x"}`), chat.Event{})
		exactly(t, draw(es, c, time.Time{}), sides("web_fetch  x", "1,0 s"))
		c = turn()
		c.ApplyAt(start("t", "", "web_fetch", `{"path":"x"}`), began)
		exactly(t, draw(es, c, after(2*time.Second)), sides("▌ web_fetch  x", "2 s"))
	})

	t.Run("the message of the person and the end of the turn", func(t *testing.T) {
		var c chat.Chat
		c.ApplyAt(chat.Event{Type: chat.TurnStarted}, began)
		c.ApplyAt(chat.Event{Type: chat.User, Text: "hola\nchau"}, began)
		c.ApplyAt(chat.Event{Type: chat.Text, ID: "1.0", Text: "bueno"}, after(time.Second))
		c.ApplyAt(chat.Event{Type: chat.TurnEnded, Result: chat.Done}, after(12*time.Second))
		exactly(t, draw(es, c, time.Time{}),
			"▌", "▌  hola"+strings.Repeat(" ", width-18)+"10:42", "▌  chau", "▌", "", "bueno", "", "12 s "+strings.Repeat("─", width-11))
		// without times, neither is made up
		c = chat.Chat{}
		apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, Text: "hola"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		exactly(t, draw(es, c, time.Time{}), "▌", "▌  hola", "▌")
	})

	t.Run("saved chats read the same", func(t *testing.T) {
		var e chat.Event
		if err := json.Unmarshal([]byte(`{"type":"tool_ended","id":"t"}`), &e); err != nil || e.Count != nil {
			t.Errorf("%+v, %v", e, err)
		}
		out, _ := json.Marshal(chat.Event{Type: chat.ToolEnded, Count: ptr(0)})
		mustContain(t, string(out), `"count":0`)
	})
}
