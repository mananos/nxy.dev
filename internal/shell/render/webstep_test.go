package render

import (
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestWebSteps(t *testing.T) {
	const width = 100
	en := words.New("en")
	began := time.Date(2026, 1, 2, 10, 42, 0, 0, time.Local)

	// turn is a turn with tools, each one with how long it ran.
	turn := func(steps ...[2]chat.Event) chat.Chat {
		var c chat.Chat
		c.Apply(chat.Event{Type: chat.TurnStarted})
		for _, s := range steps {
			c.ApplyAt(s[0], began)
			c.ApplyAt(s[1], began.Add(400*time.Millisecond))
		}
		return c
	}
	tool := func(id, name string, action chat.Action, input string, end chat.Event) [2]chat.Event {
		return [2]chat.Event{called(id, name, action, input), ended(id, end)}
	}
	search := func(id, input string, end chat.Event) [2]chat.Event {
		return tool(id, "web_search", chat.ActionWebSearch, input, end)
	}
	read := func(id, input string, end chat.Event) [2]chat.Event {
		return tool(id, "fetch_content", chat.ActionWebRead, input, end)
	}
	paint := func(w *words.Words, c chat.Chat, width int) (raw, seen string) {
		s := newScreen(t, width, 100)
		raw = (&Painter{Words: w}).Paint(View{Words: w, Chat: c, Width: width, Height: 100})
		s.write(raw)
		out, _, _ := strings.Cut(s.text(), "\n\n╭─ nxy")
		return raw, strings.TrimRight(unmargined(strings.Trim(out, "\n")), "\n")
	}
	sides := func(left, right string) string {
		return left + strings.Repeat(" ", width-6-Width(left)-Width(right)) + right
	}
	exactly := func(t *testing.T, w *words.Words, c chat.Chat, rows ...string) {
		t.Helper()
		want := strings.Join(rows, "\n")
		if _, got := paint(w, c, width); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	}

	found := chat.Web{Searcher: "Exa", Found: ptr(5), Pages: []chat.Page{
		{URL: "https://pkg.go.dev/context", Title: "context package - Go Packages"},
		{URL: "https://go.dev/blog/context", Title: "Go Concurrency Patterns: Context"},
		{URL: "https://example.com/3", Title: "tres"},
	}}
	page := func(url string, part, parts int) chat.Event {
		return chat.Event{Text: "el contenido de la página", Web: &chat.Web{Pages: []chat.Page{{URL: url}}, Part: part, Parts: parts}}
	}

	t.Run("what was searched and read", func(t *testing.T) {
		c := turn(
			search("s", `{"query":"go context WithCancelCause"}`, chat.Event{Text: "lo que dijo", Web: &found}),
			read("a", `{"url":"https://pkg.go.dev/context"}`, page("https://pkg.go.dev/context", 1, 4)),
			read("b", `{"url":"https://go.dev/blog/context"}`, page("https://go.dev/blog/context", 0, 0)),
		)
		exactly(t, es, c,
			sides("Buscó en la web  go context WithCancelCause", "Exa   5 páginas   0,4 s"),
			"  pkg.go.dev/context    context package - Go Packages",
			"  go.dev/blog/context   Go Concurrency Patterns: Context",
			"  y 3 más",
			"",
			sides("Leyó    pkg.go.dev/context", "parte 1 de 4   0,4 s"),
			sides("Leyó    go.dev/blog/context", "0,4 s"),
		)
		exactly(t, en, c,
			sides("Searched the web  go context WithCancelCause", "Exa   5 pages   0.4 s"),
			"  pkg.go.dev/context    context package - Go Packages",
			"  go.dev/blog/context   Go Concurrency Patterns: Context",
			"  and 3 more",
			"",
			sides("Read       pkg.go.dev/context", "part 1 of 4   0.4 s"),
			sides("Read       go.dev/blog/context", "0.4 s"),
		)
	})

	t.Run("what was searched goes on under itself", func(t *testing.T) {
		c := turn(search("s", `{"queries":["context.WithCancelCause Go documentation","pkg.go.dev context WithCancelCause and Cause"]}`,
			chat.Event{Text: "lo que dijo", Web: &chat.Web{Searcher: "Exa", Found: ptr(5)}}))
		_, seen := paint(es, c, 78)
		rows := strings.Split(seen, "\n")
		if len(rows) < 2 || !strings.HasPrefix(rows[1], strings.Repeat(" ", Width("Buscó en la web  "))) || strings.HasPrefix(rows[1], strings.Repeat(" ", Width("Buscó en la web   "))) {
			t.Errorf("got:\n%s", seen)
		}
	})

	t.Run("several pages at once, apart from the files", func(t *testing.T) {
		c := turn(
			tool("f", "read", chat.ActionRead, `{"path":"a.go"}`, chat.Event{}),
			read("a", `{"urls":["https://a.dev/","https://b.dev/x","https://c.dev"]}`, chat.Event{Web: &chat.Web{Pages: []chat.Page{
				{URL: "https://a.dev/", Title: "A"}, {URL: "https://b.dev/x"}, {URL: "https://c.dev"},
			}}}),
		)
		exactly(t, es, c,
			sides("Miró    a.go", "0,4 s"),
			"",
			sides("Leyó    3 páginas", "0,4 s"),
			"  a.dev     A",
			"  b.dev/x",
			"  y 1 más",
		)
	})

	t.Run("a fixed searcher that could not says it goes to no other", func(t *testing.T) {
		c := turn(
			search("l", `{"query":"uno"}`, chat.Event{Text: "429", Web: &chat.Web{Searcher: "Brave", Reason: chat.WebLimit, Fixed: true}}),
			search("o", `{"query":"dos"}`, chat.Event{Text: "fetch failed", Web: &chat.Web{Searcher: "Brave", Reason: chat.WebOffline, Fixed: true}}),
			search("f", `{"query":"tres"}`, chat.Event{Text: "Error: 500", Failed: true, Web: &chat.Web{Searcher: "Brave", Fixed: true}}),
		)
		_, seen := paint(es, c, width)
		if n := strings.Count(seen, "El buscador está fijo: no se pasa a otro."); n != 2 {
			t.Errorf("%d times:\n%s", n, seen)
		}
		if !strings.Contains(seen, "El buscador está fijo: probá más tarde.") || strings.Contains(seen, "sumá la clave") {
			t.Errorf("at its limit:\n%s", seen)
		}
		if _, seen = paint(es, turn(search("ok", `{"query":"uno"}`, chat.Event{Web: &chat.Web{Searcher: "Brave", Found: ptr(5), Fixed: true}})), width); strings.Contains(seen, "fijo") {
			t.Errorf("said of one that could:\n%s", seen)
		}
	})

	t.Run("what could not", func(t *testing.T) {
		c := turn(
			read("a", `{"url":"http://192.168.0.1"}`, chat.Event{Text: "nxy bloqueó esta herramienta", Failed: true, Blocked: true,
				Web: &chat.Web{Pages: []chat.Page{{URL: "http://192.168.0.1"}}, Reason: chat.WebLocal}}),
			search("b", `{"query":"router openwrt vlan"}`, chat.Event{Text: "fetch failed", Web: &chat.Web{Reason: chat.WebOffline}}),
			search("c", `{"query":"router openwrt vlan"}`, chat.Event{Text: "429", Failed: true, Web: &chat.Web{Searcher: "Exa", Reason: chat.WebLimit}}),
		)
		exactly(t, es, c,
			sides("Leyó    192.168.0.1", "× es de tu red: no se abre"),
			"",
			sides("Buscó en la web  router openwrt vlan", "× sin conexión"),
			"",
			sides("Buscó en la web  router openwrt vlan", "× Exa llegó a su límite gratis"),
			"  Probá más tarde, o sumá la clave de otro buscador: Brave, Tavily, Kagi y más.",
		)
		exactly(t, en, c,
			sides("Read       192.168.0.1", "× on your network: not opened"),
			"",
			sides("Searched the web  router openwrt vlan", "× no connection"),
			"",
			sides("Searched the web  router openwrt vlan", "× Exa reached its free limit"),
			"  Try later, or add the key of another searcher: Brave, Tavily, Kagi and more.",
		)

		for searcher, said := range map[string]string{"": "× el buscador llegó a su límite", "Brave": "× Brave llegó a su límite"} {
			c := turn(search("c", `{"query":"x"}`, chat.Event{Failed: true, Web: &chat.Web{Searcher: searcher, Reason: chat.WebLimit}}))
			if _, got := paint(es, c, width); !strings.Contains(got, said) {
				t.Errorf("searcher %q:\n%s", searcher, got)
			}
		}
	})

	t.Run("a failure with no reason is a common one", func(t *testing.T) {
		c := turn(search("s", `{"queries":["uno","dos"]}`, chat.Event{Text: "algo salió mal", Failed: true}))
		exactly(t, es, c,
			sides("Buscó en la web  uno · dos × falló", "0,4 s"),
			"  algo salió mal",
		)
	})

	t.Run("what a page says is not obeyed", func(t *testing.T) {
		evil := "uno\x1b]0;robado\x07 \x1b[2Jdos\r\ntres\u202ecuatro\u0007\u009b31m " + strings.Repeat("漢字", 80)
		c := turn(
			search("s", `{"query":"q\u001b[2J\u202e\nfin"}`, chat.Event{Web: &chat.Web{Searcher: "Ex\x1b[2Ja", Found: ptr(2), Pages: []chat.Page{
				{URL: "https://a.dev/\u202egpj\x1b[2J\n" + strings.Repeat("x", 200), Title: evil},
				{URL: "https://b.dev", Title: evil},
			}}}),
			read("a", `{"url":"https://b.dev"}`, page("https://b.dev/\x1b]0;robado\x07\u2066\nfin", 0, 0)),
		)
		for _, width := range []int{width, 40} {
			raw, got := paint(es, c, width)
			for _, bad := range []string{"\x1b]0;", "\x1b[2J\n", "robado\x07", "\u202e", "\u2066", "\u009b", "\x07"} {
				if strings.Contains(raw, bad) {
					t.Errorf("width %d: %q reached the terminal", width, bad)
				}
			}
			rows := strings.Split(got, "\n")
			at := -1
			for i, r := range rows {
				if strings.HasPrefix(r, "  b.dev") {
					at = i
				}
			}
			// each page takes one row, however long it is
			if at < 1 || !strings.HasPrefix(rows[at-1], "  a.dev/") || !strings.HasSuffix(rows[at-1], "…") || rows[at+1] != "" {
				t.Errorf("width %d:\n%s", width, got)
			}
		}
	})
}
