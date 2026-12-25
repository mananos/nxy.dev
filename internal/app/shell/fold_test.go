package shell

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestFold(t *testing.T) {
	const ctrlO, ctrlT = "\x0f", "\x14"
	w := start(t)
	w.happen(chat.Event{Type: chat.TurnStarted},
		chat.Event{Type: chat.Thinking, ID: "p", Text: "idea oculta"},
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"ls"}`)},
		chat.Event{Type: chat.ToolEnded, ID: "t", Text: "uno\ndos\ntres\ncuatro\ncinco"},
		chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm, Title: "sigo?"}})
	w.sees("sigo?")

	// also with a question in the box
	w.type_(ctrlO)
	w.until("the long is opened", func(s string) bool { return strings.Contains(s, "  uno") })
	w.type_(ctrlT)
	w.until("the thought is opened", func(s string) bool { return strings.Contains(s, "idea oculta") })
	w.type_(ctrlO + ctrlT)
	w.until("both are folded", func(s string) bool {
		return !strings.Contains(s, "  uno") && !strings.Contains(s, "idea oculta")
	})
}
