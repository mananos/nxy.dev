package chat

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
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
			events: []Event{ask("q"), {Type: Answered, ID: "no", Answer: &Answer{Confirmed: new(bool)}}},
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
			events: []Event{ask("q"), {Type: Answered, ID: "q", Answer: &Answer{Confirmed: new(bool)}}},
			items:  []Item{{Kind: KindQuestion, ID: "q", Question: &Ask{Kind: AskConfirm, Title: "borrar?"}, Answer: &Answer{Confirmed: new(bool)}}},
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
		apply(Event{Type: Usage, Usage: &Spend{Input: ptr(1), Output: ptr(2), CacheRead: ptr(3), CacheWrite: ptr(4), Cost: ptr(0.5)}})
		apply(Event{Type: Usage, Usage: &Spend{Input: ptr(10), Output: ptr(20), CacheRead: ptr(30), CacheWrite: ptr(40), Cost: ptr(0.25)}})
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
		if want := (Spend{Input: ptr(11), Output: ptr(22), CacheRead: ptr(33), CacheWrite: ptr(44), Cost: ptr(0.75)}); !reflect.DeepEqual(ch.Usage, want) {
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

func ptr[T any](v T) *T { return &v }

func TestChat(t *testing.T) {
	t.Run("only what was reported is added, and the sum says it is partial", func(t *testing.T) {
		var ch Chat
		first := &Spend{Input: ptr(1), Output: ptr(2), CacheRead: ptr(0), CacheWrite: ptr(0), Cost: ptr(0.5), Model: "a/b", Responded: "a/c"}
		ch.Apply(Event{Type: Usage, Usage: first})
		if ch.Usage.Partial || ch.Usage.Model != "" || ch.Usage.Responded != "" {
			t.Errorf("whole: %+v", ch.Usage)
		}
		before := ch.Usage
		ch.Apply(Event{Type: Usage, Usage: &Spend{Input: ptr(10)}})
		want := Spend{Input: ptr(11), Output: ptr(2), CacheRead: ptr(0), CacheWrite: ptr(0), Cost: ptr(0.5), Partial: true}
		if !reflect.DeepEqual(ch.Usage, want) {
			t.Errorf("usage = %+v", ch.Usage)
		}
		if *before.Input != 1 || *first.Input != 1 {
			t.Error("an earlier snapshot or event changed")
		}
	})
	t.Run("nothing reported stays absent", func(t *testing.T) {
		var ch Chat
		ch.Apply(Event{Type: Usage, Usage: &Spend{}})
		data, err := json.Marshal(ch.Usage)
		if err != nil || string(data) != `{"partial":true}` {
			t.Errorf("%s %v", data, err)
		}
	})
	t.Run("a partial sum added to another", func(t *testing.T) {
		var ch Chat
		ch.Apply(Event{Type: Usage, Usage: &Spend{Input: ptr(1), Output: ptr(1), CacheRead: ptr(1), CacheWrite: ptr(1), Cost: ptr(1.0), Partial: true}})
		if !ch.Usage.Partial {
			t.Errorf("usage = %+v", ch.Usage)
		}
	})
	t.Run("the turn keeps the trouble of the last one", func(t *testing.T) {
		var ch Chat
		ch.Apply(started())
		ch.Apply(Event{Type: TurnEnded, Result: Failed, Text: "no", Trouble: TroubleLimit})
		if ch.Turn.Trouble != TroubleLimit {
			t.Errorf("turn = %+v", ch.Turn)
		}
		ch.Apply(started())
		if ch.Turn.Trouble != "" {
			t.Errorf("new turn = %+v", ch.Turn)
		}
	})
	t.Run("a problem keeps its cause", func(t *testing.T) {
		cause := errors.New("boom")
		var err error = &Problem{Trouble: TroubleCut, Err: cause}
		if err.Error() != "boom" || !errors.Is(err, cause) {
			t.Errorf("%v", err)
		}
	})
}

func TestApplyKeepsWhatAToolDoes(t *testing.T) {
	var c Chat
	for _, e := range []Event{
		{Type: TurnStarted},
		{Type: ToolStarted, ID: "t", Tool: "edit", Action: ActionEdit},
		{Type: ToolEnded, ID: "t", Lines: &Lines{Added: 2}},
	} {
		c.Apply(e)
	}
	if it := c.Items[0]; it.Action != ActionEdit || it.Lines == nil || *it.Lines != (Lines{Added: 2}) {
		t.Errorf("item = %+v", it)
	}
}

func TestApplyAt(t *testing.T) {
	at := func(s int) time.Time { return time.Date(2026, 1, 2, 3, 0, s, 0, time.UTC) }
	tool := func(typ Type, id string) Event { return Event{Type: typ, ID: id, Tool: "bash"} }

	t.Run("a tool and the turn know how long they took", func(t *testing.T) {
		var ch Chat
		ch.ApplyAt(started(), at(1))
		ch.ApplyAt(tool(ToolStarted, "t"), at(2))
		ch.ApplyAt(Event{Type: ToolOutput, ID: "t", Text: "x"}, at(3))
		ch.ApplyAt(tool(ToolEnded, "t"), at(5))
		ch.ApplyAt(ask("q"), at(6))
		ch.ApplyAt(ask("q"), at(7)) // asked again: it waits since the first time
		ch.ApplyAt(Event{Type: Answered, ID: "q", Answer: &Answer{Confirmed: new(bool)}}, at(8))
		ch.ApplyAt(ended(Stopped), at(9))
		if it := ch.Items[0]; !it.Began.Equal(at(2)) || !it.Ended.Equal(at(5)) {
			t.Errorf("tool: %v %v", it.Began, it.Ended)
		}
		if it := ch.Items[1]; !it.Began.Equal(at(6)) || !it.Ended.Equal(at(8)) {
			t.Errorf("question: %v %v", it.Began, it.Ended)
		}
		if !ch.Turn.Began.Equal(at(1)) || !ch.Turn.Ended.Equal(at(9)) {
			t.Errorf("turn: %v %v", ch.Turn.Began, ch.Turn.Ended)
		}
		ch.ApplyAt(ended(Done), at(20)) // nothing was running
		if !ch.Turn.Ended.Equal(at(9)) {
			t.Errorf("turn ended again: %v", ch.Turn.Ended)
		}
		data, err := json.Marshal(ch)
		if err != nil || strings.Contains(string(data), "2026") {
			t.Errorf("the times are not part of the JSON: %s %v", data, err)
		}
	})

	t.Run("what was thought knows when the last of it came", func(t *testing.T) {
		var ch Chat
		ch.ApplyAt(started(), at(1))
		ch.ApplyAt(Event{Type: Thinking, ID: "p", Delta: "a "}, at(2))
		ch.ApplyAt(Event{Type: Thinking, ID: "p", Delta: "ver"}, at(5))
		ch.ApplyAt(Event{Type: Thinking, ID: "p", Text: "a ver"}, at(9)) // nothing new in it
		ch.ApplyAt(ended(Done), at(20))
		if it := ch.Items[0]; !it.Began.Equal(at(2)) || !it.Ended.Equal(at(5)) {
			t.Errorf("thought: %v %v", it.Began, it.Ended)
		}
	})

	t.Run("absent without a time", func(t *testing.T) {
		var ch Chat
		for _, e := range []Event{started(), tool(ToolStarted, "t"), tool(ToolEnded, "t"), ended(Done)} {
			ch.Apply(e)
		}
		if it := ch.Items[0]; !it.Began.IsZero() || !it.Ended.IsZero() || !ch.Turn.Began.IsZero() || !ch.Turn.Ended.IsZero() {
			t.Errorf("%+v %+v", it, ch.Turn)
		}
	})

	t.Run("absent in what was cut", func(t *testing.T) {
		var ch Chat
		ch.ApplyAt(ask("antes"), at(1))
		ch.ApplyAt(Event{Type: Answered, ID: "antes", Answer: &Answer{Cancelled: true}}, at(2))
		ch.ApplyAt(started(), at(3))
		ch.ApplyAt(tool(ToolStarted, "t"), at(4))
		ch.ApplyAt(Event{Type: TurnEnded, Result: Failed, Trouble: TroubleCut}, at(50))
		if !ch.Items[0].Ended.IsZero() || !ch.Items[1].Ended.IsZero() || !ch.Turn.Ended.IsZero() {
			t.Errorf("%+v %+v", ch.Items, ch.Turn)
		}
		if !ch.Items[1].Began.Equal(at(4)) || !ch.Turn.Began.Equal(at(3)) {
			t.Errorf("the start is known: %v %v", ch.Items[1].Began, ch.Turn.Began)
		}
	})
}

func TestTasks(t *testing.T) {
	half := []Task{{Text: "a", State: TaskDone}, {Text: "b", State: TaskActive}}
	all := []Task{{Text: "a", State: TaskDone}, {Text: "b", State: TaskDone}}
	var c Chat
	c.Apply(started())
	c.Apply(Event{Type: Tasks, Tasks: half})
	c.Apply(Event{Type: TurnEnded, Result: Done})
	c.Apply(started())
	if !reflect.DeepEqual(c.Tasks, half) {
		t.Fatalf("an unfinished list is lost: %+v", c.Tasks)
	}
	c.Apply(Event{Type: Tasks, Tasks: all})
	c.Apply(started()) // the same turn goes on
	if !reflect.DeepEqual(c.Tasks, all) {
		t.Fatalf("gone within its turn: %+v", c.Tasks)
	}
	c.Apply(Event{Type: TurnEnded, Result: Done})
	if !reflect.DeepEqual(c.Tasks, all) {
		t.Fatalf("gone at the end: %+v", c.Tasks)
	}
	c.Apply(started())
	if c.Tasks != nil {
		t.Errorf("a list all done stays: %+v", c.Tasks)
	}
}

func TestReviewed(t *testing.T) {
	at := func(s int) time.Time { return time.Date(2026, 1, 2, 3, 0, s, 0, time.UTC) }
	call := func(id string) Event { return Event{Type: ToolStarted, ID: id, Tool: "bash", Action: ActionRun} }

	t.Run("the step is marked with the time, and replays the same from what was saved", func(t *testing.T) {
		events := []Event{
			started(), call("a"), {Type: ToolReviewed, ID: "a"}, {Type: ToolEnded, ID: "a"},
			call("b"), {Type: ToolEnded, ID: "b"},
			{Type: ToolReviewed, ID: "b"}, // it is over
			{Type: ToolReviewed, ID: "no"},
			{Type: Usage, Usage: &Spend{Input: ptr(5), Cost: ptr(0.25), Review: true}},
		}
		var live, replayed Chat
		for i, e := range events {
			live.ApplyAt(e, at(i))
			data, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			var saved Event
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			replayed.ApplyAt(saved, at(i))
		}
		if a := live.Items[0]; !a.Reviewed || !a.ReviewedAt.Equal(at(2)) {
			t.Errorf("reviewed: %+v", a)
		}
		if b := live.Items[1]; b.Reviewed || !b.ReviewedAt.IsZero() {
			t.Errorf("not reviewed: %+v", b)
		}
		if !reflect.DeepEqual(live, replayed) {
			t.Errorf("replayed: %+v\nlive: %+v", replayed, live)
		}
	})
	t.Run("what reviewing spent is added once to the whole and also apart", func(t *testing.T) {
		var ch Chat
		ch.Apply(Event{Type: Usage, Usage: &Spend{Input: ptr(100), Cost: ptr(0.5)}})
		if ch.Reviewing != nil {
			t.Errorf("reviewing with no review: %+v", ch.Reviewing)
		}
		ch.Apply(Event{Type: Usage, Usage: &Spend{Input: ptr(10), Cost: ptr(0.25), Review: true}}) // outside a turn: it came late
		before := ch.Reviewing
		ch.Apply(Event{Type: Usage, Usage: &Spend{Input: ptr(1), Cost: ptr(0.125), Review: true}})
		if want := (Spend{Input: ptr(111), Cost: ptr(0.875)}); !reflect.DeepEqual(ch.Usage, want) {
			t.Errorf("usage = %+v", ch.Usage)
		}
		if want := (&Spend{Input: ptr(11), Cost: ptr(0.375)}); !reflect.DeepEqual(ch.Reviewing, want) {
			t.Errorf("reviewing = %+v", ch.Reviewing)
		}
		if *before.Input != 10 {
			t.Error("an earlier snapshot changed")
		}
	})
	t.Run("a cost that was not reported leaves both partial, never 0", func(t *testing.T) {
		var ch Chat
		ch.Apply(Event{Type: Usage, Usage: &Spend{Input: ptr(7), Review: true}})
		want := Spend{Input: ptr(7), Partial: true}
		if !reflect.DeepEqual(ch.Usage, want) || ch.Reviewing == nil || !reflect.DeepEqual(*ch.Reviewing, want) {
			t.Errorf("usage = %+v, reviewing = %+v", ch.Usage, ch.Reviewing)
		}
	})
}
