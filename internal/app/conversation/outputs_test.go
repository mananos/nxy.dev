package conversation

import (
	"reflect"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestKeptOutputs: what a chat is gone on with are the whole outputs of its
// steps that were trimmed, from the oldest.
func TestKeptOutputs(t *testing.T) {
	step := func(id, text string, o *chat.Output) chat.Item {
		return chat.Item{Kind: chat.KindTool, ID: id, Text: text, Output: o}
	}
	got := kept([]chat.Item{
		step("1", "uno entero", &chat.Output{ID: "aa"}),
		step("2", "sin recortar", nil),
		step("3", "de antes", &chat.Output{}),
		step("4", "dos entero", &chat.Output{ID: "bb"}),
	})
	if want := []chat.Kept{{ID: "aa", Text: "uno entero"}, {ID: "bb", Text: "dos entero"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("kept = %+v", got)
	}
}
