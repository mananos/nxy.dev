package pi

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// record is the fields of Pi's events that are read, all types together.
type record struct {
	Type    string     `json:"type"`
	Message *piMessage `json:"message"`
	Update  struct {
		Type         string `json:"type"`
		ContentIndex int    `json:"contentIndex"`
		Delta        string `json:"delta"`
		Content      string `json:"content"`
	} `json:"assistantMessageEvent"`

	ToolCallID    string          `json:"toolCallId"`
	ToolName      string          `json:"toolName"`
	Args          json.RawMessage `json:"args"`
	PartialResult *result         `json:"partialResult"`
	Result        *result         `json:"result"` // of a tool or of a compaction
	IsError       bool            `json:"isError"`

	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`

	Attempt      int    `json:"attempt"`
	MaxAttempts  int    `json:"maxAttempts"`
	DelayMS      int    `json:"delayMs"`
	ErrorMessage string `json:"errorMessage"`

	Level   string `json:"level"`
	Reason  string `json:"reason"` // of a compaction
	Aborted bool   `json:"aborted"`
}

type piMessage struct {
	Role         string          `json:"role"`
	Content      json.RawMessage `json:"content"` // a string or a list of blocks
	Usage        *usage          `json:"usage"`
	StopReason   string          `json:"stopReason"`
	ErrorMessage string          `json:"errorMessage"`
	API          string          `json:"api"`
	Provider     string          `json:"provider"`
	Model        string          `json:"model"`         // the one asked for
	Answered     string          `json:"responseModel"` // only if another one answered
}

type block struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
	Data     string `json:"data"` // of an image, in base64
}

// imageBlock is how Pi names an image, in a block and in what a model takes.
const imageBlock = "image"

// sentMessage is a message with images that Pi was given and did not deliver
// yet: what it delivers has neither their names nor their sizes.
type sentMessage struct {
	text   string
	images []chat.Image
}

type result struct {
	Content json.RawMessage `json:"content"`
	Summary string          `json:"summary"`
	Usage   *usage          `json:"usage"`
	Details json.RawMessage `json:"details"` // of a shape of each tool
}

type usage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Cost       struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

// translator turns the records of one Pi process into chat events. The zero
// value only needs words; it is not safe for concurrent use.
type translator struct {
	words *words.Words // of what nxy says in the events
	// messages counts the assistant messages: Pi starts contentIndex again in
	// each one, so a block id needs both.
	messages int
	// stopReason and failure are those of the last assistant message.
	stopReason, failure string
	// sent are the messages with images that wait to be delivered.
	sent []*sentMessage
	// answering says that a response of the model is under way, and tools how
	// many calls are.
	answering bool
	tools     int
	// price is what the extension told of the chosen model.
	price priceTold
}

// spentEvents is the event of what a message says it used, if it says it.
func (t *translator) spentEvents(m *piMessage) []chat.Event {
	if m.Usage == nil {
		return nil
	}
	return one(chat.Event{Type: chat.Usage, Usage: t.spend(m)})
}

// busy says that Pi is in the middle of a response or of a tool: it is not
// delivering a message of its queue.
func (t *translator) busy() bool { return t.answering || t.tools > 0 }

// expect keeps a message with images until Pi delivers it.
func (t *translator) expect(text string, images []chat.Image) *sentMessage {
	m := &sentMessage{text, images}
	t.sent = append(t.sent, m)
	return m
}

// forget drops a message that will not be delivered; nil is none.
func (t *translator) forget(m *sentMessage) {
	t.sent = slices.DeleteFunc(t.sent, func(o *sentMessage) bool { return o == m })
}

// shrunkNotes is what Pi adds at the end of a message whose images it shrank.
var shrunkNotes = regexp.MustCompile(`\n(\n\[Image: original \d+x\d+, displayed at \d+x\d+\. Multiply coordinates by [\d.]+ to map to original image\.\])+$`)

// person is the message of the person Pi delivers. One with images has what is
// saved of those that were sent, and not the notes Pi adds about them.
func (t *translator) person(content json.RawMessage) chat.Event {
	e := chat.Event{Type: chat.User, Text: textOf(content)}
	var data []string
	for _, b := range blocks(content) {
		if b.Type == imageBlock {
			data = append(data, b.Data)
		}
	}
	if len(data) == 0 {
		return e
	}
	bare := shrunkNotes.ReplaceAllString(e.Text, "")
	// among those of the same text, that of the same data: Pi changes the data
	// of the ones it shrinks, and then it is the oldest one
	var found *sentMessage
	for _, m := range t.sent {
		if m.text != e.Text && m.text != bare {
			continue
		}
		same := slices.EqualFunc(m.images, data, func(i chat.Image, d string) bool {
			return base64.StdEncoding.EncodeToString(i.Data) == d
		})
		if found == nil || same {
			found = m
		}
		if same {
			break
		}
	}
	if found == nil { // Pi changed the text, as with a template
		i := slices.IndexFunc(t.sent, func(m *sentMessage) bool { return len(m.images) == len(data) })
		if i < 0 {
			return e
		}
		found = t.sent[i]
	}
	t.forget(found)
	e.Text = bare
	for _, i := range found.images {
		e.Images = append(e.Images, i.Picture)
	}
	return e
}

// translate returns the events of one record. What it does not know, or cannot
// read, gives none.
func (t *translator) translate(line []byte) []chat.Event {
	var r record
	if json.Unmarshal(line, &r) != nil {
		return nil
	}
	switch r.Type {
	case "agent_start":
		t.answering, t.tools = false, 0
		return one(chat.Event{Type: chat.TurnStarted})
	case "agent_settled":
		t.answering, t.tools = false, 0
		return one(t.settled(r.Aborted))
	case "message_start":
		return t.started(r.Message)
	case "message_update":
		return t.update(r)
	case "message_end":
		return t.ended(r.Message)
	case "tool_execution_start":
		t.tools++
		if workTool(r.ToolName) { // no step: what it does is seen by itself
			return nil
		}
		return one(chat.Event{Type: chat.ToolStarted, ID: r.ToolCallID, Tool: r.ToolName, Input: r.Args, Action: actionOf(r.ToolName)})
	case "tool_execution_update":
		if workTool(r.ToolName) {
			return nil
		}
		return one(chat.Event{Type: chat.ToolOutput, ID: r.ToolCallID, Text: r.PartialResult.text()})
	case "tool_execution_end":
		t.tools = max(t.tools-1, 0)
		if workTool(r.ToolName) {
			return nil
		}
		e := chat.Event{Type: chat.ToolEnded, ID: r.ToolCallID, Text: r.Result.shown(t.words), Failed: r.IsError}
		if r.ToolName == "edit" && !r.IsError {
			e.Lines, e.Changes = r.Result.edited()
		}
		if !r.IsError {
			e.Count = r.Result.count(r.ToolName)
		}
		e.Web = r.Result.web(r.ToolName, r.IsError)
		return one(e)
	case "queue_update":
		return one(chat.Event{Type: chat.Queue, Queue: &chat.Pending{Steering: r.Steering, FollowUp: r.FollowUp}})
	case "auto_retry_start":
		return one(chat.Event{Type: chat.Retry, Retry: &chat.Attempt{
			Number: r.Attempt, Max: r.MaxAttempts, DelayMS: r.DelayMS, Error: r.ErrorMessage,
			Trouble: trouble(r.ErrorMessage),
		}})
	case "auto_retry_end":
		return one(chat.Event{Type: chat.Retry})
	case "compaction_start":
		return one(chat.Event{Type: chat.Compacting})
	case "compaction_end":
		return t.compacted(r)
	case "thinking_level_changed":
		return one(chat.Event{Type: chat.Effort, Effort: r.Level})
	}
	return nil
}

// actionOf is what a tool of Pi does.
func actionOf(tool string) chat.Action {
	switch tool {
	case "read", "ls":
		return chat.ActionRead
	case locateTool:
		return chat.ActionLocate
	case "grep", "find", recallTool:
		return chat.ActionSearch
	case learnTool, ruleTool:
		return chat.ActionNote
	case "edit", "write":
		return chat.ActionEdit
	case "bash":
		return chat.ActionRun
	case "web_search", "source_check":
		return chat.ActionWebSearch
	case "fetch_content", "get_search_content":
		return chat.ActionWebRead
	}
	return ""
}

// edited counts the lines of the diff Pi shows of an edit, each one starting with
// "+", "-" or a space, and gives them. The count is nil without a diff, and the
// lines if some of it is not understood.
func (r *result) edited() (*chat.Lines, []chat.Change) {
	var details struct {
		Diff string `json:"diff"`
	}
	if r == nil || json.Unmarshal(r.Details, &details) != nil || details.Diff == "" {
		return nil, nil
	}
	n := &chat.Lines{}
	var changes []chat.Change
	understood := true
	for _, l := range strings.Split(details.Diff, "\n") {
		switch {
		case strings.HasPrefix(l, "+"):
			n.Added++
		case strings.HasPrefix(l, "-"):
			n.Removed++
		}
		if cutLine.MatchString(l) {
			changes = addChange(changes, chat.ChangeCut, 0, "")
			continue
		}
		m := diffLine.FindStringSubmatch(l)
		if m == nil {
			understood = false
			continue
		}
		number, err := strconv.Atoi(m[2])
		understood = understood && err == nil
		changes = addChange(changes, chat.Sign(m[1]), number, m[3])
	}
	if !understood {
		changes = nil
	}
	return n, changes
}

var (
	// diffLine is a line of the diff of an edit, with its number padded with
	// spaces, and cutLine what stands for those left out.
	diffLine = regexp.MustCompile(`^([-+ ]) *(\d+)(?: (.*))?$`)
	cutLine  = regexp.MustCompile(`^ +\.\.\.$`)
	// moreLines ends what was read up to the limit that was asked for.
	moreLines = regexp.MustCompile(`\n\n\[\d+ more lines in file\. Use offset=\d+ to continue\.\]$`)
	// grepLine tells a match, with ":", from a line around it, with "-".
	grepLine = regexp.MustCompile(`^.*?(:\d+: |-\d+- )`)
)

// count is the lines a read gave or the results of a search. It is nil unless Pi
// returned all of them.
func (r *result) count(tool string) *int {
	if r == nil {
		return nil
	}
	var details map[string]any
	if len(r.Details) > 0 && json.Unmarshal(r.Details, &details) != nil {
		return nil
	}
	if tool == "grep" {
		delete(details, "linesTruncated") // long lines are cut, none is left out
	}
	if len(details) > 0 { // some limit was reached, or it is not of text
		return nil
	}
	out, n := r.text(), 0
	switch tool {
	case "read":
		image := slices.ContainsFunc(blocks(r.Content), func(b block) bool { return b.Type != "text" })
		if image || out == "" || moreLines.MatchString(out) {
			return nil
		}
		n = strings.Count(strings.TrimSuffix(out, "\n"), "\n") + 1
	case "grep":
		if out == "No matches found" {
			break
		}
		list, _, _ := strings.Cut(out, "\n\n") // what follows is about the list
		for _, l := range strings.Split(list, "\n") {
			if m := grepLine.FindStringSubmatch(l); m != nil && m[1][0] == ':' {
				n++
			}
		}
		if n == 0 {
			return nil
		}
	case "find":
		if out == "No files found matching pattern" {
			break
		}
		if out == "" {
			return nil
		}
		n = strings.Count(strings.TrimSuffix(out, "\n"), "\n") + 1
	default:
		return nil
	}
	return &n
}

func one(e chat.Event) []chat.Event { return []chat.Event{e} }

// started counts a new assistant message, or shows what the person said.
func (t *translator) started(m *piMessage) []chat.Event {
	switch {
	case m == nil:
	case m.Role == "assistant":
		t.messages++
		t.answering = true
	case m.Role == "user":
		return one(t.person(m.Content))
	}
	return nil
}

func (t *translator) blockID(index int) string {
	return fmt.Sprintf("%d.%d", t.messages, index)
}

// update is a piece of a block being written. Tool calls are not read here:
// tool_execution_start brings them whole.
func (t *translator) update(r record) []chat.Event {
	u := r.Update
	e := chat.Event{Type: chat.Text, ID: t.blockID(u.ContentIndex)}
	if strings.HasPrefix(u.Type, "thinking_") {
		e.Type = chat.Thinking
	}
	switch u.Type {
	case "text_delta", "thinking_delta":
		e.Delta = u.Delta
	case "text_end", "thinking_end":
		e.Text = u.Content
	}
	if e.Delta == "" && e.Text == "" {
		return nil
	}
	return one(e)
}

// ended takes the finished message as the authority over its blocks and
// reports what it spent. A tool result spends when the tool used a model.
func (t *translator) ended(m *piMessage) []chat.Event {
	if m == nil {
		return nil
	}
	var out []chat.Event
	if m.Role == "assistant" {
		t.answering = false
		t.stopReason, t.failure = m.StopReason, m.ErrorMessage
		for i, b := range blocks(m.Content) {
			switch {
			case b.Type == "text" && b.Text != "":
				out = append(out, chat.Event{Type: chat.Text, ID: t.blockID(i), Text: b.Text})
			case b.Type == "thinking" && b.Thinking != "":
				out = append(out, chat.Event{Type: chat.Thinking, ID: t.blockID(i), Text: b.Thinking})
			}
		}
	}
	return append(out, t.spentEvents(m)...)
}

func (t *translator) settled(aborted bool) chat.Event {
	e := chat.Event{Type: chat.TurnEnded, Result: chat.Done}
	switch {
	case aborted:
		e.Result = chat.Stopped
	case t.stopReason == "error":
		e.Result, e.Text, e.Trouble = chat.Failed, t.failure, trouble(t.failure)
	case t.stopReason == "length":
		e.Result, e.Trouble = chat.Failed, chat.TroubleTooLong
		e.Text = cmp.Or(t.failure, t.words.Say("pi.cut_answer"))
	}
	t.stopReason, t.failure = "", ""
	return e
}

// compacted ends a compaction. Without a result it was aborted or failed.
func (t *translator) compacted(r record) []chat.Event {
	if r.Result == nil {
		out := one(chat.Event{Type: chat.Compacted, Failed: true})
		// the one the person asked for says why in its response
		if r.ErrorMessage != "" && r.Reason != "manual" {
			out = append(out, warning(t.words.Say("pi.compaction_failed", "why", r.ErrorMessage)))
		}
		return out
	}
	return append(one(chat.Event{Type: chat.Compacted, Text: r.Result.Summary}), t.spentEvents(&piMessage{Usage: r.Result.Usage})...)
}

// spent is what a message says it used. Pi puts a 0 in what the provider did
// not report.
func spent(m *piMessage) []chat.Event {
	u := m.Usage
	if u == nil {
		return nil
	}
	s := &chat.Spend{}
	if u.Input != 0 || u.Output != 0 || u.CacheRead != 0 || u.CacheWrite != 0 {
		s.Input, s.Output = &u.Input, &u.Output
		if u.CacheRead != 0 || reportsCache(m.API) {
			s.CacheRead = &u.CacheRead
		}
		if u.CacheWrite != 0 || reportsCache(m.API) {
			s.CacheWrite = &u.CacheWrite
		}
	}
	if u.Cost.Total != 0 { // with tokens, a 0 is a price nobody knows
		s.Cost = &u.Cost.Total
	}
	if m.Model != "" {
		s.Model = m.Provider + "/" + m.Model
		switch {
		case m.Answered != "":
			s.Responded = m.Provider + "/" + m.Answered
		case m.StopReason != "error": // a failed call may have had no answer
			s.Responded = s.Model
		}
	}
	return one(chat.Event{Type: chat.Usage, Usage: s})
}

// reportsCache says whether the protocol counts cache reads and writes, so that
// a 0 means there were none.
func reportsCache(api string) bool {
	return api == "anthropic-messages" || api == "bedrock-converse-stream"
}

func blocks(content json.RawMessage) []block {
	var out []block
	if json.Unmarshal(content, &out) != nil {
		return nil
	}
	return out
}

// textOf joins the text of a content that is a string or a list of blocks.
func textOf(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var out strings.Builder
	for _, b := range blocks(content) {
		out.WriteString(b.Text) // only text blocks have it
	}
	return out.String()
}

// shown is what is kept of a result to be shown: what nxy says before what the
// web brought is only for the model.
func (r *result) shown(w *words.Words) string {
	if r != nil {
		if b := blocks(r.Content); len(b) > 0 && b[0].Text == w.Say("pi.web.data") {
			var out strings.Builder
			for _, one := range b[1:] {
				out.WriteString(one.Text)
			}
			return out.String()
		}
	}
	return r.text()
}

func (r *result) text() string {
	if r == nil {
		return ""
	}
	return textOf(r.Content)
}
