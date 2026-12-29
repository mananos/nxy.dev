package pi

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// feed translates a stream of Pi records the way the process reader does.
func feed(t *testing.T, r io.Reader) []chat.Event {
	t.Helper()
	tr := translator{words: es}
	var out []chat.Event
	err := readLines(r,
		func(line []byte) { out = append(out, tr.translate(line)...) },
		func() { out = append(out, lineTooLong(es)) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func apply(events []chat.Event) chat.Chat {
	var c chat.Chat
	for _, e := range events {
		c.Apply(e)
	}
	return c
}

func lines(records ...string) io.Reader {
	return strings.NewReader(strings.Join(records, "\n") + "\n")
}

const (
	start   = `{"type":"agent_start"}`
	message = `{"type":"message_start","message":{"role":"assistant","content":[],"stopReason":"pending"}}`
	settled = `{"type":"agent_settled","aborted":false}`
)

func delta(text string) string {
	quoted, _ := json.Marshal(text)
	return `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":` + string(quoted) + `}}`
}

func texts(c chat.Chat) []string {
	var out []string
	for _, it := range c.Items {
		out = append(out, it.Text)
	}
	return out
}

func TestTranslate(t *testing.T) {
	t.Run("what a tool does and the lines of an edit", func(t *testing.T) {
		tr := translator{words: es}
		event := func(line string) chat.Event {
			t.Helper()
			out := tr.translate([]byte(line))
			if len(out) != 1 {
				t.Fatalf("%s: %+v", line, out)
			}
			return out[0]
		}
		for tool, want := range map[string]chat.Action{
			"read": chat.ActionRead, "ls": chat.ActionRead, "grep": chat.ActionSearch, "find": chat.ActionSearch,
			"edit": chat.ActionEdit, "write": chat.ActionEdit, "bash": chat.ActionRun, "otra": "",
		} {
			if e := event(`{"type":"tool_execution_start","toolCallId":"c","toolName":"` + tool + `","args":{}}`); e.Action != want {
				t.Errorf("%s: action %q, want %q", tool, e.Action, want)
			}
		}
		const diff = `" 1 a\n-2 b\n+2 c\n+3 d\n     ..."`
		end := func(tool, rest string) chat.Event {
			t.Helper()
			return event(`{"type":"tool_execution_end","toolCallId":"c","toolName":"` + tool + `",` + rest + `}`)
		}
		e := end("edit", `"result":{"content":"ok","details":{"diff":`+diff+`}},"isError":false`)
		if e.Lines == nil || *e.Lines != (chat.Lines{Added: 2, Removed: 1}) {
			t.Errorf("lines = %+v", e.Lines)
		}
		wantChanges := []chat.Change{
			{Sign: chat.ChangeKept, Number: 1, Text: "a"}, {Sign: chat.ChangeRemoved, Number: 2, Text: "b"},
			{Sign: chat.ChangeAdded, Number: 2, Text: "c"}, {Sign: chat.ChangeAdded, Number: 3, Text: "d"}, {Sign: chat.ChangeCut},
		}
		if !reflect.DeepEqual(e.Changes, wantChanges) {
			t.Errorf("changes = %+v", e.Changes)
		}
		// padded numbers and empty lines, as Pi writes them
		e = end("edit", `"result":{"content":"ok","details":{"diff":"    ...\n-  9 \n+ 10   x"}},"isError":false`)
		wantChanges = []chat.Change{
			{Sign: chat.ChangeCut}, {Sign: chat.ChangeRemoved, Number: 9}, {Sign: chat.ChangeAdded, Number: 10, Text: "  x"},
		}
		if !reflect.DeepEqual(e.Changes, wantChanges) {
			t.Errorf("changes = %+v", e.Changes)
		}
		// one that is not understood gives none
		if e := end("edit", `"result":{"content":"ok","details":{"diff":"+1 a\n@@ otro @@"}},"isError":false`); e.Changes != nil {
			t.Errorf("changes = %+v", e.Changes)
		}
		for _, e := range []chat.Event{
			end("edit", `"result":{"content":"no"},"isError":true`),
			end("edit", `"result":{"content":"ok","details":"otra cosa"},"isError":false`),
			end("bash", `"result":{"content":"ok","details":{"diff":`+diff+`}},"isError":false`),
		} {
			if e.Lines != nil || e.Changes != nil || e.Text == "" {
				t.Errorf("ended = %+v", e)
			}
		}
	})

	t.Run("the lines of a write", func(t *testing.T) {
		n, changes := countLines("a\nb\n", "a\nc\n")
		want := []chat.Change{
			{Sign: chat.ChangeKept, Number: 1, Text: "a"}, {Sign: chat.ChangeRemoved, Number: 2, Text: "b"},
			{Sign: chat.ChangeAdded, Number: 2, Text: "c"},
		}
		if n == nil || *n != (chat.Lines{Added: 1, Removed: 1}) || !reflect.DeepEqual(changes, want) {
			t.Errorf("%+v, %+v", n, changes)
		}
		// far apart, what is between them is cut
		between := strings.Repeat("=\n", 20)
		_, changes = countLines("x\n"+between+"y\n", "X\n"+between+"Y\n")
		if len(changes) != 11 || changes[5] != (chat.Change{Sign: chat.ChangeCut}) || changes[10].Number != 22 {
			t.Errorf("%+v", changes)
		}
		// a huge one is capped, in lines and in the length of each
		n, changes = countLines("", strings.Repeat(strings.Repeat("é", 2000)+"\n", 1000))
		if n.Added != 1000 || len(changes) != maxChanges || len([]rune(changes[0].Text)) != maxChangeText {
			t.Errorf("%+v, %d", n, len(changes))
		}
	})

	t.Run("how much a tool read or found, only if it came whole", func(t *testing.T) {
		count := func(tool, result string, failed bool) *int {
			t.Helper()
			tr := translator{words: es}
			line, err := json.Marshal(map[string]any{"type": "tool_execution_end", "toolCallId": "c", "toolName": tool,
				"result": json.RawMessage(result), "isError": failed})
			if err != nil {
				t.Fatal(err)
			}
			return tr.translate(line)[0].Count
		}
		for _, c := range []struct {
			tool, result string
			want         int // -1: not known
		}{
			{"read", `{"content":"a\nb\nc\n"}`, 3},
			{"read", `{"content":"a\n\nc"}`, 3},
			{"read", `{"content":"a","details":{"truncation":{"truncated":true}}}`, -1},
			{"read", `{"content":"a\n\n[7 more lines in file. Use offset=2 to continue.]"}`, -1},
			{"read", `{"content":[{"type":"text","text":"Read image file [image/png]"},{"type":"image"}]}`, -1},
			{"read", `{"content":""}`, -1},
			{"grep", `{"content":"a.go:1: x\na.go-2- y\nb.go:9: x"}`, 2},
			{"grep", `{"content":"No matches found"}`, 0},
			{"grep", `{"content":"a.go:1: x…\n\n[Some lines truncated]","details":{"linesTruncated":true}}`, 1},
			{"grep", `{"content":"a.go:1: x","details":{"matchLimitReached":1}}`, -1},
			{"grep", `{"content":"a.go:1: x","details":{"truncation":{}}}`, -1},
			{"find", `{"content":"a.go\nb.go"}`, 2},
			{"find", `{"content":"No files found matching pattern"}`, 0},
			{"find", `{"content":"a.go","details":{"resultLimitReached":1}}`, -1},
			{"ls", `{"content":"a.go"}`, -1},
			{"bash", `{"content":"a"}`, -1},
		} {
			got := count(c.tool, c.result, false)
			if c.want < 0 && got != nil || c.want >= 0 && (got == nil || *got != c.want) {
				t.Errorf("%s %s: %v, want %d", c.tool, c.result, got, c.want)
			}
		}
		if got := count("read", `{"content":"no existe"}`, true); got != nil {
			t.Errorf("of a failed one: %d", *got)
		}
	})

	t.Run("a whole turn", func(t *testing.T) {
		f, err := os.Open("testdata/turn.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		events := feed(t, f)
		got := apply(events)
		want := chat.Chat{
			Items: []chat.Item{
				{Kind: chat.KindUser, Text: "listá los archivos"},
				{Kind: chat.KindThinking, ID: "2.0", Text: "hay que mirar la carpeta"},
				{Kind: chat.KindText, ID: "2.1", Text: "Voy a mirar."},
				{Kind: chat.KindTool, ID: "call_1", Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"ls"}`), Text: "a.go\nb.go\n"},
				{Kind: chat.KindText, ID: "3.0", Text: "Hay dos archivos."},
			},
			Turn: chat.Turn{Result: chat.Done},
			// without an api a cacheWrite of 0 says nothing: the sum is partial
			Usage:  chat.Spend{Input: ptr(310), Output: ptr(25), CacheRead: ptr(30), CacheWrite: ptr(40), Cost: ptr(0.75), Partial: true},
			Cache:  chat.CacheUse{Sent: ptr(380), Cached: ptr(30), Partial: true},
			Effort: "high",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("chat:\n%+v\nwant:\n%+v", got, want)
		}
		var retries []*chat.Attempt
		var output []string
		for _, e := range events {
			switch e.Type {
			case chat.Retry:
				retries = append(retries, e.Retry)
			case chat.ToolOutput:
				output = append(output, e.Text)
			}
		}
		wantRetries := []*chat.Attempt{{Number: 1, Max: 3, DelayMS: 2000, Error: "529 overloaded", Trouble: chat.TroubleServer}, nil}
		if !reflect.DeepEqual(retries, wantRetries) {
			t.Errorf("retries = %+v", retries)
		}
		if !reflect.DeepEqual(output, []string{"a.go\n"}) {
			t.Errorf("partial output = %q", output)
		}
	})

	t.Run("two messages of a turn keep their blocks apart", func(t *testing.T) {
		c := apply(feed(t, lines(start, message, delta("uno"), message, delta("dos"), settled)))
		if got := texts(c); !reflect.DeepEqual(got, []string{"uno", "dos"}) {
			t.Errorf("texts = %q", got)
		}
	})

	t.Run("how a turn ends", func(t *testing.T) {
		failed := `{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"se rompió"}}`
		cases := []struct {
			name    string
			records []string
			result  chat.Result
			err     string
		}{
			{"done", []string{start, settled}, chat.Done, ""},
			{"stopped", []string{start, failed, `{"type":"agent_settled","aborted":true}`}, chat.Stopped, ""},
			{"failed", []string{start, message, failed, settled}, chat.Failed, "se rompió"},
			{"the error of an earlier turn is forgotten", []string{start, failed, settled, start, settled}, chat.Done, ""},
		}
		for _, tc := range cases {
			c := apply(feed(t, lines(tc.records...)))
			if c.Turn.Running || c.Turn.Result != tc.result || c.Turn.Error != tc.err {
				t.Errorf("%s: turn = %+v", tc.name, c.Turn)
			}
		}
	})

	t.Run("a failed turn says its trouble", func(t *testing.T) {
		end := func(reason, message string) string {
			return `{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"` + reason + `","errorMessage":"` + message + `"}}`
		}
		for _, tc := range []struct {
			record string
			want   chat.Trouble
		}{
			{end("error", "529 overloaded"), chat.TroubleServer},
			{end("error", ""), chat.TroubleOther},
			{end("length", ""), chat.TroubleTooLong},
		} {
			c := apply(feed(t, lines(start, message, tc.record, settled)))
			if c.Turn.Result != chat.Failed || c.Turn.Trouble != tc.want || c.Turn.Error == "" && tc.want == chat.TroubleTooLong {
				t.Errorf("%s: turn = %+v", tc.record, c.Turn)
			}
		}
	})

	t.Run("what was spent, and what nobody said", func(t *testing.T) {
		spend := func(api, usage, more string) chat.Spend {
			t.Helper()
			events := feed(t, lines(`{"type":"message_end","message":{"role":"assistant","api":"`+api+
				`","provider":"p","model":"elegido",`+more+`"content":[],"stopReason":"stop","usage":`+usage+`}}`))
			if len(events) != 1 || events[0].Usage == nil {
				t.Fatalf("events = %+v", events)
			}
			return *events[0].Usage
		}
		const free = `{"input":5,"output":2,"cacheRead":0,"cacheWrite":0,"cost":{"total":0}}`
		for _, tc := range []struct {
			name string
			got  chat.Spend
			want chat.Spend
		}{
			{"all zero is not reported", spend("anthropic-messages", `{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"cost":{"total":0}}`, ""),
				chat.Spend{Model: "p/elegido", Responded: "p/elegido"}},
			{"an api that reports the cache", spend("anthropic-messages", free, ""),
				chat.Spend{Input: ptr(5), Output: ptr(2), CacheRead: ptr(0), CacheWrite: ptr(0), Model: "p/elegido", Responded: "p/elegido"}},
			{"an api that does not", spend("openai-responses", free, `"responseModel":"otro",`),
				chat.Spend{Input: ptr(5), Output: ptr(2), Model: "p/elegido", Responded: "p/otro"}},
		} {
			if !reflect.DeepEqual(tc.got, tc.want) {
				got, _ := json.Marshal(tc.got)
				want, _ := json.Marshal(tc.want)
				t.Errorf("%s: %s, want %s", tc.name, got, want)
			}
		}
	})

	t.Run("queue and compaction", func(t *testing.T) {
		c := apply(feed(t, lines(start,
			`{"type":"queue_update","steering":["ahora"],"followUp":["después"]}`,
			`{"type":"compaction_start","reason":"threshold"}`)))
		want := chat.Pending{Steering: []string{"ahora"}, FollowUp: []string{"después"}}
		if !reflect.DeepEqual(c.Queue, want) || !c.Compacting {
			t.Errorf("queue = %+v, compacting = %v", c.Queue, c.Compacting)
		}
		c = apply(feed(t, lines(start,
			`{"type":"compaction_start","reason":"threshold"}`,
			`{"type":"compaction_end","reason":"threshold","result":{"summary":"resumen","usage":{"input":7,"output":3,"cost":{"total":0.1}}},"aborted":false}`)))
		if c.Compacting || !reflect.DeepEqual(texts(c), []string{"resumen"}) || c.Usage.Input == nil || *c.Usage.Input != 7 {
			t.Errorf("compacted: %+v", c)
		}
		c = apply(feed(t, lines(start,
			`{"type":"compaction_start","reason":"threshold"}`,
			`{"type":"compaction_end","reason":"threshold","aborted":false,"errorMessage":"sin cupo"}`)))
		if c.Compacting || len(c.Items) != 1 || c.Items[0].Kind != chat.KindNotice || !strings.Contains(c.Items[0].Text, "sin cupo") {
			t.Errorf("failed compaction: %+v", c)
		}
	})

	t.Run("only LF cuts a record", func(t *testing.T) {
		text := "uno\u2028dos\u2029tres"
		// written raw, as Pi may: they are valid inside a JSON string
		raw := `{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"` + text + `"}}`
		c := apply(feed(t, strings.NewReader(start+"\r\n"+message+"\r\n"+raw+"\r\n"+settled)))
		if got := texts(c); !reflect.DeepEqual(got, []string{text}) || c.Turn.Result != chat.Done {
			t.Errorf("texts = %q, turn = %+v", got, c.Turn)
		}
	})

	t.Run("a line over the limit is dropped and reading goes on", func(t *testing.T) {
		huge := delta(strings.Repeat("x", maxLine))
		c := apply(feed(t, lines(start, message, huge, delta("sigue"), settled)))
		if len(c.Items) != 2 || c.Items[0].Kind != chat.KindNotice || c.Items[0].Level != "warning" || c.Items[1].Text != "sigue" {
			t.Errorf("items = %d, turn = %+v", len(c.Items), c.Turn)
		}
		var sizes []int
		dropped := 0
		in := append(bytes.Repeat([]byte("a"), maxLine), '\r', '\n')
		in = append(in, bytes.Repeat([]byte("b"), maxLine+1)...)
		err := readLines(bytes.NewReader(in),
			func(line []byte) { sizes = append(sizes, len(line)) },
			func() { dropped++ })
		if err != nil || !reflect.DeepEqual(sizes, []int{maxLine}) || dropped != 1 {
			t.Errorf("sizes = %v, dropped = %d, err = %v", sizes, dropped, err)
		}
	})

	t.Run("broken and unknown records are ignored", func(t *testing.T) {
		got := feed(t, lines(`{"type":"message_update",`, `no es JSON`, ``, `null`,
			`{"type":"algo_nuevo"}`, `{"type":"message_update"}`, `{"type":"message_end"}`,
			`{"type":"tool_execution_start","toolCallId":5}`))
		if len(got) != 0 {
			t.Errorf("events = %+v", got)
		}
	})
}

func ptr[T any](v T) *T { return &v }
