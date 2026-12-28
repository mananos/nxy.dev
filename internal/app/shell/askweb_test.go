package shell

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Without a terminal a search without a yes is blocked, and it is said where it
// went and how to give the yes.
func TestAskWeb(t *testing.T) {
	for _, c := range []struct {
		lang   string
		search chat.Search
		says   []string
	}{
		{"es", chat.Search{Query: "go context", Searcher: "Exa", Site: "exa.ai"},
			[]string{"go context", "Exa (exa.ai)", "nxy shell", "Sí, y no preguntar más"}},
		{"en", chat.Search{Query: "go context", Searcher: "Exa", Site: "exa.ai"},
			[]string{"go context", "Exa (exa.ai)", "nxy shell", "Yes, and don't ask again"}},
		{"es", chat.Search{Query: "go context"}, []string{"go context", "no se puede saber a qué buscador"}},
	} {
		o := &oneShot{events: []chat.Event{
			{Type: chat.TurnStarted},
			{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "web_search", Message: "go context", Search: &c.search}},
			{Type: chat.Text, ID: "a", Text: "sin buscar"},
			{Type: chat.TurnEnded, Result: chat.Done},
		}, records: make(chan session.Record, 10)}
		var out, errs bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		err := RunPlain(ctx, PlainConfig{Chat: o, Words: words.New(c.lang), Out: &out, Errors: &errs, Quiet: 50 * time.Millisecond}, "buscá")
		if err != nil || len(o.answers) != 1 {
			t.Fatalf("%+v, %v", o.answers, err)
		}
		if a := o.answers[0].answer; a.Confirmed == nil || *a.Confirmed || a.Always {
			t.Fatalf("%+v", a)
		}
		for _, want := range c.says {
			if !strings.Contains(errs.String(), want) {
				t.Errorf("%q does not say %q", errs.String(), want)
			}
		}
		if strings.Contains(errs.String(), "--no-ask") {
			t.Errorf("--no-ask does not let a search run: %q", errs.String())
		}
	}
}
