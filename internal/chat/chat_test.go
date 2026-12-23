package chat

import (
	"encoding/json"
	"reflect"
	"testing"
)

func started() Event { return Event{Type: TurnStarted} }

func ended(r Result) Event { return Event{Type: TurnEnded, Result: r} }

func delta(id, s string) Event { return Event{Type: Text, ID: id, Delta: s} }

func text(id, s string) Event { return Event{Type: Text, ID: id, Text: s} }

func block(id, s string, open bool) Item {
	return Item{Kind: KindText, ID: id, Text: s, Open: open}
}

func ask(id string) Event {
	return Event{Type: Question, ID: id, Question: &Ask{Kind: AskConfirm, Title: "borrar?"}}
}

func asked(id string) Item {
	return Item{Kind: KindQuestion, ID: id, Open: true, Question: &Ask{Kind: AskConfirm, Title: "borrar?"}}
}

func TestApply(t *testing.T) {
	cases := []struct {
		name   string
		events []Event
		items  []Item
		from   int // what the last Apply returns
	}{
		{
			name:   "delta appends",
			events: []Event{started(), delta("a", "ho"), delta("a", "la")},
			items:  []Item{block("a", "hola", true)},
		},
		{
			name:   "text replaces",
			events: []Event{started(), delta("a", "ho"), text("a", "chau")},
			items:  []Item{block("a", "chau", true)},
		},
		{
			name:   "empty delta keeps the text",
			events: []Event{started(), delta("a", "ho"), delta("a", "")},
			items:  []Item{block("a", "ho", true)},
			from:   1,
		},
		{
			name:   "change in an earlier item",
			events: []Event{started(), {Type: User, Text: "hola"}, delta("a", "x"), delta("b", "y"), delta("a", "z")},
			items:  []Item{{Kind: KindUser, Text: "hola"}, block("a", "xz", true), block("b", "y", true)},
			from:   1,
		},
		{
			name:   "thinking and text with the same id are two blocks",
			events: []Event{started(), {Type: Thinking, ID: "0", Delta: "mm"}, delta("0", "si")},
			items:  []Item{{Kind: KindThinking, ID: "0", Text: "mm", Open: true}, block("0", "si", true)},
			from:   1,
		},
		{
			name: "tool lifecycle",
			events: []Event{
				started(),
				{Type: ToolStarted, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`)},
				{Type: ToolOutput, ID: "t", Delta: "a"},
				{Type: ToolOutput, ID: "t", Delta: "b"},
				{Type: ToolOutput, ID: "t", Text: "abc"},
				{Type: ToolEnded, ID: "t", Failed: true},
			},
			items: []Item{{Kind: KindTool, ID: "t", Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`), Text: "abc", Failed: true}},
		},
		{
			name:   "the same id in another turn does not touch the earlier one",
			events: []Event{started(), delta("a", "uno"), ended(Done), started(), delta("a", "dos")},
			items:  []Item{block("a", "uno", false), block("a", "dos", true)},
			from:   1,
		},
		{
			name: "a tool id of an earlier turn is unknown",
			events: []Event{
				started(), {Type: ToolStarted, ID: "t", Tool: "bash"}, {Type: ToolEnded, ID: "t"}, ended(Done),
				started(), {Type: ToolOutput, ID: "t", Delta: "x"},
			},
			items: []Item{{Kind: KindTool, ID: "t", Tool: "bash"}},
			from:  1,
		},
		{
			name:   "a second turn_started keeps the turn",
			events: []Event{started(), delta("a", "x"), started(), delta("a", "y")},
			items:  []Item{block("a", "xy", true)},
		},
		{
			name:   "unknown ids change nothing",
			events: []Event{started(), delta("a", "x"), {Type: ToolOutput, ID: "no", Delta: "y"}},
			items:  []Item{block("a", "x", true)},
			from:   1,
		},
		{
			name:   "ending an unknown tool changes nothing",
			events: []Event{started(), {Type: ToolEnded, ID: "no"}},
			items:  nil,
		},
		{
			name:   "answering an unknown question changes nothing",
			events: []Event{ask("q"), {Type: Answered, ID: "no", Answer: &Answer{Confirmed: true}}},
			items:  []Item{asked("q")},
			from:   1,
		},
		{
			name:   "unknown event type changes nothing",
			events: []Event{started(), delta("a", "x"), {Type: "otro", ID: "a"}},
			items:  []Item{block("a", "x", true)},
			from:   1,
		},
		{
			name:   "blocks and tools outside a turn are ignored",
			events: []Event{started(), ended(Stopped), delta("a", "tarde"), {Type: ToolStarted, ID: "t"}},
			items:  nil,
		},
		{
			name:   "question outside a turn is answered",
			events: []Event{ask("q"), {Type: Answered, ID: "q", Answer: &Answer{Confirmed: true}}},
			items:  []Item{{Kind: KindQuestion, ID: "q", Question: &Ask{Kind: AskConfirm, Title: "borrar?"}, Answer: &Answer{Confirmed: true}}},
		},
		{
			name:   "notice and compacted add items",
			events: []Event{{Type: Notice, Text: "ojo", Level: "warning"}, {Type: Compacting}, {Type: Compacted, Text: "resumen"}},
			items:  []Item{{Kind: KindNotice, Text: "ojo", Level: "warning"}, {Kind: KindCompacted, Text: "resumen"}},
			from:   1,
		},
	}
	for _, r := range []Result{Done, Stopped, Failed} {
		cases = append(cases, struct {
			name   string
			events []Event
			items  []Item
			from   int
		}{
			name: "turn end closes everything: " + string(r),
			events: []Event{
				ask("antes"), started(), delta("a", "x"), {Type: Thinking, ID: "b", Delta: "y"},
				{Type: ToolStarted, ID: "t", Tool: "bash"}, ask("q"), ended(r),
			},
			items: []Item{
				{Kind: KindQuestion, ID: "antes", Question: &Ask{Kind: AskConfirm, Title: "borrar?"}, Cancelled: true},
				block("a", "x", false),
				{Kind: KindThinking, ID: "b", Text: "y"},
				{Kind: KindTool, ID: "t", Tool: "bash", Cancelled: true},
				{Kind: KindQuestion, ID: "q", Question: &Ask{Kind: AskConfirm, Title: "borrar?"}, Cancelled: true},
			},
		})
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ch Chat
			from := 0
			for _, e := range c.events {
				from = ch.Apply(e)
			}
			if !reflect.DeepEqual(ch.Items, c.items) {
				t.Errorf("items = %+v, want %+v", ch.Items, c.items)
			}
			if from != c.from {
				t.Errorf("from = %d, want %d", from, c.from)
			}
		})
	}

	t.Run("state outside the items", func(t *testing.T) {
		var ch Chat
		apply := func(e Event) {
			t.Helper()
			if got := ch.Apply(e); got != len(ch.Items) {
				t.Errorf("%s: from = %d, want %d", e.Type, got, len(ch.Items))
			}
		}
		apply(started())
		if !ch.Turn.Running {
			t.Error("turn not running")
		}
		apply(Event{Type: Model, Model: "opus"})
		apply(Event{Type: Effort, Effort: "high"})
		apply(Event{Type: Queue, Queue: &Pending{Steering: []string{"a"}, FollowUp: []string{"b"}}})
		apply(Event{Type: Usage, Usage: &Spend{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4, Cost: 0.5}})
		apply(Event{Type: Usage, Usage: &Spend{Input: 10, Output: 20, CacheRead: 30, CacheWrite: 40, Cost: 0.25}})
		apply(Event{Type: Retry, Retry: &Attempt{Number: 1, Max: 3}})
		apply(Event{Type: Compacting})
		apply(Event{Type: Session, Session: "/sesiones/uno.jsonl"})
		if ch.Model != "opus" || ch.Effort != "high" {
			t.Errorf("model, effort = %q, %q", ch.Model, ch.Effort)
		}
		if ch.Session != "/sesiones/uno.jsonl" {
			t.Errorf("session = %q", ch.Session)
		}
		if !reflect.DeepEqual(ch.Queue, Pending{Steering: []string{"a"}, FollowUp: []string{"b"}}) {
			t.Errorf("queue = %+v", ch.Queue)
		}
		if want := (Spend{Input: 11, Output: 22, CacheRead: 33, CacheWrite: 44, Cost: 0.75}); ch.Usage != want {
			t.Errorf("usage = %+v", ch.Usage)
		}
		if ch.Retry == nil || ch.Retry.Number != 1 || !ch.Compacting {
			t.Errorf("retry = %+v, compacting = %v", ch.Retry, ch.Compacting)
		}
		apply(Event{Type: TurnEnded, Result: Failed, Text: "se cayo"})
		if ch.Turn.Running || ch.Turn.Result != Failed || ch.Turn.Error != "se cayo" {
			t.Errorf("turn = %+v", ch.Turn)
		}
		if ch.Retry != nil || ch.Compacting {
			t.Errorf("after end: retry = %+v, compacting = %v", ch.Retry, ch.Compacting)
		}
		apply(started())
		if ch.Turn.Result != "" || ch.Turn.Error != "" {
			t.Errorf("new turn = %+v", ch.Turn)
		}
		apply(Event{Type: Retry, Retry: &Attempt{Number: 1}})
		apply(Event{Type: Retry})
		if ch.Retry != nil {
			t.Errorf("retry = %+v", ch.Retry)
		}
	})
}
