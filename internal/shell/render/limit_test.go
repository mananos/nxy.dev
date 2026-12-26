package render

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestLimit(t *testing.T) {
	const credits = chat.Trouble("credits")
	for _, l := range []struct{ lang, name, todo, again, retry string }{
		{"es", "Faltan créditos", "Elegí otro modelo con /model.", "Elegí otro modelo con /model y reintentá con Ctrl+R.", "Reintento 1: "},
		{"en", "Credits needed", "Choose another model with /model.", "Choose another model with /model, then retry with Ctrl+R.", "Retry 1: "},
	} {
		w := words.New(l.lang)
		if got := TroubleWords(w, credits); got != l.name {
			t.Errorf("name: %q", got)
		}
		if got, want := Explain(w, credits, "why"), l.name+": why\n"+l.todo; got != want {
			t.Errorf("Explain: %q, want %q", got, want)
		}
		if got := todo(w, credits, "why", true); got != l.again {
			t.Errorf("again: %q", got)
		}
		for _, trouble := range []chat.Trouble{chat.TroubleLimit, credits} {
			got := Retrying(w, chat.Attempt{Number: 1, Trouble: trouble, Error: "Claude quota exceeded"})
			if want := l.retry + strings.ToLower(TroubleWords(w, trouble)); got != want {
				t.Errorf("retrying: %q, want %q", got, want)
			}
		}
	}
}
