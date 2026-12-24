package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

var (
	t0     = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	header = Header{Version: Version, ID: "01ABC", Dir: "/home/ana/app", Engine: "pi", Created: t0}
)

func delta(typ chat.Type, id, s string) chat.Event { return chat.Event{Type: typ, ID: id, Delta: s} }

func live(events []chat.Event) chat.Chat {
	var c chat.Chat
	for _, e := range events {
		c.Apply(e)
	}
	return c
}

func merged(events []chat.Event) []chat.Event {
	var m Merger
	var out []chat.Event
	for _, e := range events {
		out = append(out, m.Add(e)...)
	}
	return append(out, m.Flush()...)
}

// file is a session file with one record per event.
func file(t *testing.T, events []chat.Event) []byte {
	t.Helper()
	data, err := header.Line()
	if err != nil {
		t.Fatal(err)
	}
	for i := range events {
		line, err := Record{N: i + 1, At: t0.Add(time.Duration(i+1) * time.Second), Event: &events[i]}.Line()
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, line...)
	}
	return data
}

func same(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if !bytes.Equal(g, w) {
		t.Errorf("got  %s\nwant %s", g, w)
	}
}

// talk is a turn with every kind of repeated text.
var talk = []chat.Event{
	{Type: chat.Session, Session: "/tmp/pi.jsonl"},
	{Type: chat.TurnStarted},
	{Type: chat.User, Text: "  ¿Qué hay\nen <main.go> & compañía?  "},
	delta(chat.Thinking, "1.0", "mi"),
	delta(chat.Thinking, "1.0", "ro"),
	delta(chat.Text, "1.1", "Ho"),
	delta(chat.Text, "1.1", "la"),
	{Type: chat.Text, ID: "1.1", Text: "Hola"},
	{Type: chat.Thinking, ID: "1.0", Text: "miro bien"},
	{Type: chat.ToolOutput, ID: "c1", Text: "antes de empezar"},
	{Type: chat.ToolStarted, ID: "c1", Tool: "bash", Input: json.RawMessage(`{"cmd": "a && b"}`)},
	{Type: chat.ToolOutput, ID: "c1", Text: "uno\n"},
	{Type: chat.ToolOutput, ID: "c1", Text: "uno\ndos\n"},
	{Type: chat.ToolOutput, ID: "c1", Text: "uno\ndos\ntres\n"},
	{Type: chat.ToolEnded, ID: "c1", Text: "uno\ndos\ntres\n"},
	{Type: chat.ToolStarted, ID: "c2", Tool: "bash"},
	{Type: chat.ToolOutput, ID: "c2", Text: "50%"},
	{Type: chat.ToolOutput, ID: "c2", Text: "100%"},
	{Type: chat.ToolEnded, ID: "c2", Text: "100% listo", Failed: true},
	{Type: chat.Text, ID: "1.2"},
	{Type: chat.TurnStarted},
	delta(chat.Text, "1.3", "a"),
	{Type: chat.Model, Model: "opus"},
	delta(chat.Text, "1.3", "b"),
	{Type: chat.Usage, Usage: &chat.Spend{Input: ptr(10), Output: ptr(2), Cost: ptr(0.5)}},
	{Type: chat.TurnEnded, Result: chat.Done},
}

func TestMerge(t *testing.T) {
	t.Run("same snapshot", func(t *testing.T) {
		out := merged(talk)
		if len(out) >= len(talk) {
			t.Errorf("%d events out of %d", len(out), len(talk))
		}
		same(t, live(out), live(talk))
	})
	t.Run("same snapshot with a flush after every event", func(t *testing.T) {
		var m Merger
		var out []chat.Event
		for _, e := range talk {
			out = append(out, m.Add(e)...)
			out = append(out, m.Flush()...)
		}
		same(t, live(out), live(talk))
	})
	t.Run("pieces wait and go out before anything else", func(t *testing.T) {
		var m Merger
		m.Add(chat.Event{Type: chat.TurnStarted})
		for _, s := range []string{"ho", "la"} {
			if out := m.Add(delta(chat.Text, "1.0", s)); len(out) != 0 {
				t.Fatalf("written too soon: %v", out)
			}
		}
		same(t, m.Add(delta(chat.Text, "1.1", "x")), []chat.Event{delta(chat.Text, "1.0", "hola")})
		same(t, m.Add(chat.Event{Type: chat.Notice, Text: "ojo"}),
			[]chat.Event{delta(chat.Text, "1.1", "x"), {Type: chat.Notice, Text: "ojo"}})
		same(t, m.Flush(), []chat.Event(nil))
	})
	t.Run("repeated text is not written again", func(t *testing.T) {
		var m Merger
		m.Add(chat.Event{Type: chat.TurnStarted})
		m.Add(delta(chat.Text, "1.0", "hola"))
		m.Flush()
		if out := m.Add(chat.Event{Type: chat.Text, ID: "1.0", Text: "hola"}); len(out) != 0 {
			t.Errorf("repeated: %v", out)
		}
	})
	t.Run("output that only grew is a delta", func(t *testing.T) {
		var m Merger
		m.Add(chat.Event{Type: chat.TurnStarted})
		m.Add(chat.Event{Type: chat.ToolStarted, ID: "c", Tool: "bash"})
		m.Add(chat.Event{Type: chat.ToolOutput, ID: "c", Text: "uno "})
		m.Flush()
		m.Add(chat.Event{Type: chat.ToolOutput, ID: "c", Text: "uno dos "})
		same(t, m.Flush(), []chat.Event{delta(chat.ToolOutput, "c", "dos ")})
		same(t, m.Add(chat.Event{Type: chat.ToolEnded, ID: "c", Text: "uno dos "}),
			[]chat.Event{{Type: chat.ToolEnded, ID: "c"}})
	})
}

func TestReplay(t *testing.T) {
	t.Run("same snapshot as live", func(t *testing.T) {
		data := file(t, merged(talk))
		if bytes.Contains(data, []byte(`\u0026`)) || bytes.Contains(data, []byte(`\u003c`)) {
			t.Error("HTML escaped")
		}
		got, err := Replay(data)
		if err != nil {
			t.Fatal(err)
		}
		same(t, got.Chat, live(talk))
		if got.Header.ID != header.ID || got.Skipped != 0 || got.Size != len(data) || got.Last != len(merged(talk)) {
			t.Errorf("%+v", got)
		}
		if out := Closing(got.Chat, "cortada"); len(out) != 0 {
			t.Errorf("nothing was open: %v", out)
		}
	})
	t.Run("cut last line", func(t *testing.T) {
		whole := file(t, talk[:3])
		got, err := Replay(append(bytes.Clone(whole), `{"n":4,"at":"2026-`...))
		if err != nil {
			t.Fatal(err)
		}
		same(t, got.Chat, live(talk[:3]))
		if got.Size != len(whole) || got.Skipped != 0 || got.Last != 3 {
			t.Errorf("size=%d skipped=%d last=%d", got.Size, got.Skipped, got.Last)
		}
	})
	t.Run("damaged lines are skipped and counted", func(t *testing.T) {
		lines := bytes.SplitAfter(file(t, talk[:3]), []byte("\n"))
		lines[1] = []byte("\x00\x00basura\n")
		lines = append(lines, []byte("{}\n"))
		got, err := Replay(bytes.Join(lines, nil))
		if err != nil {
			t.Fatal(err)
		}
		if got.Skipped != 2 || len(got.Chat.Items) != 1 {
			t.Errorf("skipped=%d items=%d", got.Skipped, len(got.Chat.Items))
		}
	})
	t.Run("unreadable header", func(t *testing.T) {
		for _, data := range []string{"", "nada\n", `{"v":1,"id":"x"}`} {
			if _, err := Replay([]byte(data)); err == nil {
				t.Errorf("%q: no error", data)
			}
		}
	})
	t.Run("open turn", func(t *testing.T) {
		got, err := Replay(file(t, []chat.Event{
			{Type: chat.TurnStarted},
			delta(chat.Text, "1.0", "a medi"),
			{Type: chat.ToolStarted, ID: "c", Tool: "bash"},
			{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskConfirm}},
			{Type: chat.Queue, Queue: &chat.Pending{FollowUp: []string{"después"}}},
			{Type: chat.Compacting},
		}))
		if err != nil {
			t.Fatal(err)
		}
		c := got.Chat
		for _, e := range Closing(c, "cortada") {
			c.Apply(e)
		}
		if c.Turn.Running || c.Turn.Result != chat.Failed || c.Turn.Error == "" || c.Turn.Trouble != chat.TroubleCut || c.Compacting || len(c.Queue.FollowUp) != 0 {
			t.Errorf("%+v", c)
		}
		for _, it := range c.Items {
			if it.Open {
				t.Errorf("open: %+v", it)
			}
		}
	})
	t.Run("open outside a turn", func(t *testing.T) {
		c := live([]chat.Event{
			{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskInput}},
			{Type: chat.Compacting},
			{Type: chat.Retry, Retry: &chat.Attempt{Number: 1}},
		})
		for _, e := range Closing(c, "cortada") {
			c.Apply(e)
		}
		if c.Items[0].Open || c.Compacting || c.Retry != nil || c.Turn.Result != "" || len(c.Items) != 1 {
			t.Errorf("%+v", c)
		}
	})
}

func TestSummary(t *testing.T) {
	add := func(s *Summary, n int, e chat.Event) {
		s.Add(Record{N: n, At: t0.Add(time.Duration(n) * time.Minute), Event: &e})
	}
	s := NewSummary(header)
	if s.Title() != "" || !s.Updated.Equal(t0) {
		t.Errorf("new: %+v", s)
	}
	add(&s, 1, chat.Event{Type: chat.TurnStarted})
	add(&s, 2, chat.Event{Type: chat.User, Text: "  Arreglá\r\n\tla función  "})
	add(&s, 3, chat.Event{Type: chat.User, Text: "otra cosa"})
	add(&s, 4, chat.Event{Type: chat.Model, Model: "opus"})
	add(&s, 5, chat.Event{Type: chat.Usage, Usage: &chat.Spend{Input: ptr(3), Cost: ptr(0.25)}})
	if !s.Running || s.Title() != "Arreglá la función" {
		t.Errorf("running=%v title=%q", s.Running, s.Title())
	}
	// it goes on from what was saved
	saved, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var again Summary
	if err := json.Unmarshal(saved, &again); err != nil {
		t.Fatal(err)
	}
	add(&again, 6, chat.Event{Type: chat.Usage, Usage: &chat.Spend{Input: ptr(4), Cost: ptr(0.25)}})
	add(&again, 7, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
	if again.Running || again.Result != chat.Stopped || again.Model != "opus" || *again.Usage.Input != 7 ||
		*again.Usage.Cost != 0.5 || again.Usage.CacheWrite != nil || again.Usage.Partial || !again.Updated.Equal(t0.Add(7*time.Minute)) {
		t.Errorf("%+v", again)
	}
	name := "  A mano\n"
	again.Add(Record{N: 8, At: t0.Add(time.Hour), Title: &name})
	if again.Title() != "A mano" || !again.Updated.Equal(t0.Add(7*time.Minute)) {
		t.Errorf("renamed: %q %v", again.Title(), again.Updated)
	}
	empty := ""
	again.Add(Record{N: 9, At: t0, Title: &empty})
	if again.Title() != "Arreglá la función" {
		t.Errorf("back to the first message: %q", again.Title())
	}

	long := NewSummary(header)
	add(&long, 1, chat.Event{Type: chat.User, Text: strings.Repeat("ñá", 100)})
	if got := long.Title(); got != strings.Repeat("ñá", 40) || utf8.RuneCountInString(got) != 80 {
		t.Errorf("long: %q", got)
	}
}

func TestRecord(t *testing.T) {
	t.Run("header", func(t *testing.T) {
		line, err := header.Line()
		if err != nil {
			t.Fatal(err)
		}
		got, err := ReadHeader(line)
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, header)
		newer := header
		newer.Version = Version + 1
		line, _ = newer.Line()
		if _, err := ReadHeader(line); !errors.Is(err, ErrNewer) {
			t.Errorf("newer: %v", err)
		}
		bad := header
		bad.ID = "../x"
		line, _ = bad.Line()
		if _, err := ReadHeader(line); err == nil {
			t.Error("bad id accepted")
		}
	})
	t.Run("one line each", func(t *testing.T) {
		title := "a <b>\nc\u2028d"
		line, err := Record{N: 1, At: t0, Title: &title}.Line()
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Count(line, []byte("\n")) != 1 || !bytes.HasSuffix(line, []byte("\n")) || !bytes.Contains(line, []byte("<b>")) {
			t.Errorf("%q", line)
		}
		got, err := ReadRecord(line)
		if err != nil || got.Title == nil || *got.Title != title {
			t.Errorf("%+v %v", got, err)
		}
	})
	t.Run("ids", func(t *testing.T) {
		for _, id := range []string{"01MAGDZ56C195NVSFFCT3BJN3R", "a-b_2"} {
			if !ValidID(id) {
				t.Errorf("%q rejected", id)
			}
		}
		for _, id := range []string{"", ".", "..", "a/b", `a\b`, "a.jsonl", "c:", "a b", "CON", "nul", "Com1", "lpt9", strings.Repeat("a", 65)} {
			if ValidID(id) {
				t.Errorf("%q accepted", id)
			}
		}
	})
	t.Run("project folder", func(t *testing.T) {
		a := ProjectDir("/home/ana/Mi App", false)
		if !strings.HasPrefix(a, "Mi-App-") || a != ProjectDir("/home/ana/Mi App/", false) {
			t.Errorf("%q", a)
		}
		if a == ProjectDir("/home/ana/mi app", false) || a == ProjectDir("/home/eva/Mi App", false) {
			t.Error("different folders share a name")
		}
		if ProjectDir(`C:\Code\App`, true) != ProjectDir("c:/code/app", true) {
			t.Error("Windows ignores case")
		}
		for _, dir := range []string{"/x/CON", "/x/nul.backup", "/x/..", "/", `C:\`, "/x/a:b*c?", "/x/" + strings.Repeat("ñ", 300)} {
			got := ProjectDir(dir, false)
			stem, _, _ := strings.Cut(got, ".")
			if got == "" || strings.ContainsAny(got, `/\:*?"<>|.`) || len(got) > 120 ||
				strings.EqualFold(stem, "CON") || strings.EqualFold(stem, "NUL") {
				t.Errorf("%q gives %q", dir, got)
			}
		}
	})
}

func ptr[T any](v T) *T { return &v }

func TestSummaryOfSavedSpend(t *testing.T) {
	// as saved before what was not reported was told apart from 0
	var old Summary
	if err := json.Unmarshal([]byte(`{"usage":{"input":10,"output":0,"cache_read":0,"cache_write":0,"cost":0},"updated":"2026-01-01T00:00:00Z"}`), &old); err != nil {
		t.Fatal(err)
	}
	want := chat.Spend{Input: ptr(10), Output: ptr(0), CacheRead: ptr(0), CacheWrite: ptr(0), Cost: ptr(0.0)}
	same(t, old.Usage, want)
	old.Add(Record{N: 1, At: t0, Event: &chat.Event{Type: chat.Usage, Usage: &chat.Spend{Input: ptr(1)}}})
	want.Input, want.Partial = ptr(11), true
	data, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	var again Summary
	if err := json.Unmarshal(data, &again); err != nil {
		t.Fatal(err)
	}
	same(t, again.Usage, want)
}
