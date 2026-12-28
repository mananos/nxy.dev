package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// unwrapped is a screen with the text of the box in one line.
func unwrapped(screen string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(screen, "│", " ")), " ")
}

// The question of a search says what is searched, where it goes and with what,
// and comes on the yes for good.
func TestAskWeb(t *testing.T) {
	const query = "go context WithCancelCause"
	draw := func(w *words.Words, search chat.Search, covers chat.Covers) (string, []Role, int) {
		ask := chat.Ask{Kind: chat.AskPermission, Title: "web_search", Message: query, Covers: covers, Search: &search}
		var roles []Role
		for _, c := range Choices(w, ask) {
			roles = append(roles, c.Role)
		}
		c := permissionFor("web_search", `{"query":"`+query+`"}`, ask)
		s := newScreen(t, 200, 30)
		s.write((&Painter{Words: w}).Paint(View{Words: w, Chat: c, Width: 200, Height: 30, Ask: &AskView{ID: "q", Selected: Marked(w, ask)}}))
		return s.text(), roles, Marked(w, ask)
	}
	exa := chat.Search{Query: query, Searcher: "Exa", Site: "exa.ai", Reuses: true}
	for lang, said := range map[string][]string{
		"es": {"Te pide permiso", "Buscar en la web", query, "Va a Exa (exa.ai), sin cuenta ni clave, que lo puede usar para mejorar su servicio.",
			"Si falla, puede ir a otro buscador: el paso dice a cuál fue.",
			"› Sí, y no preguntar más", "Sí, esta vez", "No", "Esc frenar"},
		"en": {"Permission needed", "Search the web", query, "It goes to Exa (exa.ai), with no account or key, which may use it to improve its service.",
			"If it fails, it may go to another searcher: the step says which.",
			"› Yes, and don't ask again", "Yes, this time", "No"},
	} {
		w := words.New(lang)
		said[0] = w.Say("shell.box.permission")
		got, roles, marked := draw(w, exa, chat.CoversCall)
		mustContain(t, unwrapped(got), said...)
		if !slices.Equal(roles, []Role{RoleAlways, RoleYes, RoleNo}) || marked != 1 {
			t.Errorf("%s: roles %v, marked %d", lang, roles, marked)
		}
		if strings.Contains(got, "web_search {") || strings.Contains(got, "query:") {
			t.Errorf("%s: the input of the tool is shown:\n%s", lang, got)
		}
	}

	es := words.New("es")
	for _, c := range []struct {
		search chat.Search
		says   string
	}{
		{chat.Search{Query: query, Searcher: "Brave", Site: "brave.com", Key: true}, "Va a Brave (brave.com), con tu clave."},
		{chat.Search{Query: query, Searcher: "OpenAI", Site: "openai.com", Account: true}, "Va a OpenAI (openai.com), con tu cuenta."},
		{chat.Search{Query: query, Searcher: "OpenAI, Brave", Site: "openai.com, brave.com", Account: true, Key: true},
			"Va a OpenAI, Brave (openai.com, brave.com) a la vez, con tu cuenta y tu clave."},
		{chat.Search{Query: query, Searcher: "degoog"}, "Va a degoog, sin cuenta ni clave."},
	} {
		got, _, _ := draw(es, c.search, chat.CoversCall)
		mustContain(t, unwrapped(got), c.says, "Si falla, puede ir a otro buscador")
		if strings.Contains(got, "mejorar su servicio") {
			t.Errorf("said of one that is not Exa:\n%s", got)
		}
	}

	// a fixed one does not go to another, and it is said
	for lang, says := range map[string]string{
		"es": "El buscador está fijo: si falla, no va a otro.",
		"en": "The searcher is fixed: if it fails, it does not go to another.",
	} {
		got, _, _ := draw(words.New(lang), chat.Search{Query: query, Searcher: "Brave", Site: "brave.com", Key: true, Fixed: true}, chat.CoversCall)
		mustContain(t, unwrapped(got), says)
		if strings.Contains(got, "puede ir a otro") || strings.Contains(got, "may go to another") {
			t.Errorf("%s: it may go to another:\n%s", lang, got)
		}
	}

	// without knowing where it goes there is no yes for good
	got, roles, _ := draw(es, chat.Search{Query: query}, chat.CoversOnce)
	mustContain(t, got, "No se puede saber a qué buscador va.", "› Sí, esta vez")
	if !slices.Equal(roles, []Role{RoleYes, RoleNo}) || strings.Contains(got, "no preguntar más") {
		t.Errorf("roles %v:\n%s", roles, got)
	}

	// a yes for good is not one for the chat
	ask := chat.Ask{Kind: chat.AskPermission, Title: "web_search", Message: query, Covers: chat.CoversCall, Search: &exa}
	c := permissionFor("web_search", `{}`, ask)
	c.ApplyAt(chat.Event{Type: chat.Answered, ID: "q", Answer: &chat.Answer{Confirmed: ptr(true), Always: true}}, pinnedNow)
	for _, it := range c.Items {
		if it.Kind == chat.KindQuestion {
			if got := answered(es, it); got != "sí, y no preguntar más" {
				t.Errorf("answered: %q", got)
			}
		}
	}
}

// The question of a page says its whole address and why it asks, not the name
// of the tool.
func TestAskRead(t *testing.T) {
	const address = "https://estadisticas.example.com/ver?cliente=tienda&dato=c2VjcmV0bw"
	for lang, said := range map[string][]string{
		"es": {"Leer una página", "Esta dirección puede llevar datos tuyos: la armó el modelo", "Usa la sesión que tenés abierta en el navegador."},
		"en": {"Read a page", "This address may carry data of yours: the model put it together", "It uses the session you have open in the browser."},
	} {
		w := words.New(lang)
		draw := func(input string, covers chat.Covers) string {
			ask := chat.Ask{Kind: chat.AskPermission, Title: "fetch_content", Message: input, Covers: covers, Site: "estadisticas.example.com"}
			s := newScreen(t, 200, 30)
			s.write((&Painter{Words: w}).Paint(View{Words: w, Chat: permissionFor("fetch_content", input, ask), Width: 200, Height: 30,
				Ask: &AskView{ID: "q", Selected: Marked(w, ask)}}))
			return s.text()
		}
		got := draw(`{"url":"`+address+`"}`, chat.CoversSite)
		mustContain(t, got, said[0], address, said[1])
		if strings.Contains(got, "url:") || strings.Contains(got, w.Say("shell.permission.title", "title", "fetch_content")) || strings.Contains(got, said[2]) {
			t.Errorf("%s: the inside of the tool is shown:\n%s", lang, got)
		}
		// what else it asks for is not hidden
		got = draw(`{"auth":true,"prompt":"resumí","url":"`+address+`"}`, chat.CoversOnce)
		mustContain(t, got, said[0], address, "auth: true", "prompt: resumí", said[2])
		if strings.Contains(got, said[1]) {
			t.Errorf("%s: the reason of an address is said of the session:\n%s", lang, got)
		}
	}
}
