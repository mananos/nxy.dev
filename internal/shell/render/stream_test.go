package render

import (
	"reflect"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// What is cut as it comes is the same as what is cut all at once.
func TestStreamedText(t *testing.T) {
	text := "\n\n# Título\n\nun párrafo **largo** que no entra en un renglón\r\n\n- uno\n\n```\n\ncódigo\n\n```\n\x1b[0m\n> cita\n\n\n"
	of := func(s string) chat.Chat {
		return chat.Chat{Turn: chat.Turn{Running: true}, Items: []chat.Item{
			{Kind: chat.KindUser, Text: "hola"}, {Kind: chat.KindText, Text: s, Open: true},
		}}
	}
	for _, step := range []int{1, 3, 7} {
		grown := talk{}
		for n := 0; n <= len(text); n += step {
			grown.chat = of(text[:n])
			whole := scene{chat: grown.chat}
			want := wrapAll(margined(itemLines(whole, 1)), 20, false)
			if got := grown.item(1, 20); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
				t.Fatalf("by %d, up to %q:\n%v\nwant\n%v", step, text[:n], got, want)
			}
		}
	}
}
