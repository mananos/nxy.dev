package shell

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestLimit(t *testing.T) {
	for lang, want := range map[string]string{
		"es": "Faltan créditos: why\nProbá otro modelo con --model.",
		"en": "Credits needed: why\nTry another model with --model.",
	} {
		p := &plainRun{PlainConfig: PlainConfig{Words: words.New(lang)}}
		if got := p.failure(chat.Trouble("credits"), "why"); got != want || strings.Contains(got, "/model") {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
}
