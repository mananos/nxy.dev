package chat

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Kind is what an item of the conversation is.
type Kind string

// The kinds of item.
const (
	KindUser      Kind = "user"
	KindText      Kind = "text"
	KindThinking  Kind = "thinking"
	KindTool      Kind = "tool"
	KindQuestion  Kind = "question"
	KindNotice    Kind = "notice"
	KindCompacted Kind = "compacted"
)

// Command starts a line of the text of a failure that is a command to run
// outside: it is shown whole, to be copied.
const Command = "\t"

// Item is one entry of the conversation, in the order it appeared.
type Item struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"` // of a tool, its output
	// Open: the block is still being written, the tool is running or the
	// question waits for an answer.
	Open      bool            `json:"open,omitempty"`
	Tool      string          `json:"tool,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Action    Action          `json:"action,omitempty"`
	Lines     *Lines          `json:"lines,omitempty"`
	Changes   []Change        `json:"changes,omitempty"` // see Event.Changes
	Count     *int            `json:"count,omitempty"`   // see Event.Count
	Web       *Web            `json:"web,omitempty"`     // see Event.Web
	Output    *Output         `json:"output,omitempty"`  // see Event.Output
	Places    []Place         `json:"places,omitempty"`  // see Event.Places
	Failed    bool            `json:"failed,omitempty"`
	Blocked   bool            `json:"blocked,omitempty"`   // of a tool that was not let run
	Cancelled bool            `json:"cancelled,omitempty"` // the turn ended first
	Level     string          `json:"level,omitempty"`
	Trouble   Trouble         `json:"trouble,omitempty"` // of a notice of a failure
	Question  *Ask            `json:"question,omitempty"`
	Answer    *Answer         `json:"answer,omitempty"`
	Images    []Picture       `json:"images,omitempty"` // see Event.Images
	// Reviewed: a review let this tool run, at ReviewedAt, which as the times
	// under it is not part of the JSON.
	Reviewed   bool      `json:"reviewed,omitempty"`
	ReviewedAt time.Time `json:"-"`
	// Began is when the item appeared, and Ended when a tool or a question was
	// closed, or when the last of what was thought came. Zero if not known: what
	// was cut has no end. They come from the
	// time of the records, so they are not part of the JSON.
	Began time.Time `json:"-"`
	Ended time.Time `json:"-"`
}

// Turn is the state of the current turn, or of the last one.
type Turn struct {
	Running bool    `json:"running"`
	Result  Result  `json:"result,omitempty"`
	Error   string  `json:"error,omitempty"`
	Trouble Trouble `json:"trouble,omitempty"`
	Start   int     `json:"start"` // first item of the turn
	// Began and Ended are zero if not known, as those of an Item.
	Began time.Time `json:"-"`
	Ended time.Time `json:"-"`
}

// Chat is the snapshot of a conversation. The zero value is an empty one.
type Chat struct {
	Items []Item  `json:"items"`
	Turn  Turn    `json:"turn"`
	Queue Pending `json:"queue"`
	Usage Spend   `json:"usage"` // added up over the conversation
	// Reviewing is the part of Usage that reviews spent; nil if none did.
	Reviewing  *Spend   `json:"reviewing,omitempty"`
	Cache      CacheUse `json:"cache"`
	Model      string   `json:"model,omitempty"`
	Effort     string   `json:"effort,omitempty"`
	Retry      *Attempt `json:"retry,omitempty"`
	Compacting bool     `json:"compacting,omitempty"`
	Session    string   `json:"session,omitempty"` // see Event.Session
	Brief      string   `json:"brief,omitempty"`   // the Text of the last Briefed
	// Context is the last one reported; nil if none was.
	Context *ContextUse `json:"context,omitempty"`
	// Tasks is the last list of the model. One that is all done goes when the
	// next turn starts.
	Tasks []Task `json:"tasks,omitempty"`
	// Limits are the last ones of the plan reported; nil if none was.
	Limits *PlanLimits `json:"limits,omitempty"`
}

// LastReply is the last thing the model answered, as it wrote it: its text since
// the last message or tool that was followed by any. It is "" if there is none.
func (c Chat) LastReply() string {
	var said []string
	for i := len(c.Items) - 1; i >= 0; i-- {
		it := c.Items[i]
		if (it.Kind == KindUser || it.Kind == KindTool) && len(said) > 0 {
			break
		}
		if it.Kind == KindText && strings.TrimSpace(it.Text) != "" {
			said = append(said, it.Text)
		}
	}
	slices.Reverse(said)
	return strings.Join(said, "\n\n")
}

// Apply adds an event to the snapshot and returns the index of the first item
// it changed, or len(Items) if it changed none. Blocks and tools only exist
// inside a turn: outside one their events are ignored.
func (c *Chat) Apply(e Event) int { return c.ApplyAt(e, time.Time{}) }

// ApplyAt is Apply for an event that happened at a known time.
func (c *Chat) ApplyAt(e Event, at time.Time) int {
	n := len(c.Items)
	first := c.apply(e, at)
	for i := n; i < len(c.Items); i++ {
		c.Items[i].Began = at
	}
	return first
}

func (c *Chat) apply(e Event, at time.Time) int {
	switch e.Type {
	case TurnStarted:
		if !c.Turn.Running {
			c.Turn = Turn{Running: true, Start: len(c.Items), Began: at}
			c.Retry = nil
			if !slices.ContainsFunc(c.Tasks, func(t Task) bool { return t.State != TaskDone }) {
				c.Tasks = nil
			}
		}
	case TurnEnded:
		return c.end(e, at)
	case User:
		return c.add(Item{Kind: KindUser, ID: e.ID, Text: e.Text, Images: e.Images})
	case Text:
		return c.write(KindText, e, at)
	case Thinking:
		return c.write(KindThinking, e, at)
	case ToolStarted, ToolOutput, ToolReviewed, ToolEnded:
		return c.tool(e, at)
	case Question:
		return c.ask(e)
	case Answered:
		return c.answer(e, at)
	case Queue:
		c.Queue = Pending{}
		if e.Queue != nil {
			c.Queue = *e.Queue
		}
	case Usage:
		c.spend(e.Usage)
	case Retry:
		c.Retry = e.Retry
	case Compacting:
		c.Compacting = true
	case Compacted:
		c.Compacting = false
		if e.Failed { // there is no summary to show
			break
		}
		return c.add(Item{Kind: KindCompacted, Text: e.Text})
	case Notice:
		return c.add(Item{Kind: KindNotice, Text: e.Text, Level: e.Level, Trouble: e.Trouble})
	case Model:
		c.Model = e.Model
	case Effort:
		c.Effort = e.Effort
	case Session:
		c.Session = e.Session
	case Context:
		c.Context = e.Context
	case Briefed:
		c.Brief = e.Text
	case Tasks:
		c.Tasks = e.Tasks
	case Limits:
		c.Limits = e.Limits
	}
	return len(c.Items)
}

func (c *Chat) add(it Item) int {
	c.Items = append(c.Items, it)
	return len(c.Items) - 1
}

// find returns the index of the item of that kind and id at from or later, or -1.
func (c *Chat) find(kind Kind, id string, from int) int {
	for i := len(c.Items) - 1; i >= from; i-- {
		if c.Items[i].Kind == kind && c.Items[i].ID == id {
			return i
		}
	}
	return -1
}

// put replaces the text of an item or appends to it, and reports whether it changed.
func (it *Item) put(e Event) bool {
	old := it.Text
	switch {
	case e.Delta != "":
		it.Text += e.Delta
	case e.Text != "":
		it.Text = e.Text
	}
	return it.Text != old
}

func (c *Chat) write(kind Kind, e Event, at time.Time) int {
	if !c.Turn.Running {
		return len(c.Items)
	}
	i := c.find(kind, e.ID, c.Turn.Start)
	if i < 0 {
		it := Item{Kind: kind, ID: e.ID, Open: true}
		it.put(e)
		if kind == KindThinking {
			it.Ended = at
		}
		return c.add(it)
	}
	if !c.Items[i].put(e) {
		return len(c.Items)
	}
	if kind == KindThinking {
		c.Items[i].Ended = at
	}
	return i
}

func (c *Chat) tool(e Event, at time.Time) int {
	if !c.Turn.Running {
		return len(c.Items)
	}
	i := c.find(KindTool, e.ID, c.Turn.Start)
	if e.Type == ToolStarted {
		if i >= 0 {
			return len(c.Items)
		}
		return c.add(Item{Kind: KindTool, ID: e.ID, Tool: e.Tool, Input: e.Input, Action: e.Action, Open: true})
	}
	if i < 0 {
		return len(c.Items)
	}
	it := &c.Items[i]
	if e.Type == ToolReviewed {
		if !it.Open {
			return len(c.Items)
		}
		it.Reviewed, it.ReviewedAt = true, at
		return i
	}
	changed := it.put(e)
	if e.Type == ToolEnded {
		it.Open, it.Failed, it.Blocked, it.Lines = false, e.Failed, e.Blocked, e.Lines
		it.Count, it.Changes, it.Web, it.Output, it.Places = e.Count, e.Changes, e.Web, e.Output, e.Places
		it.Ended = at
		changed = true
	}
	if !changed {
		return len(c.Items)
	}
	return i
}

// pending returns the index of the unanswered question with that id, or -1.
// Questions may come outside a turn, so the whole conversation is searched.
func (c *Chat) pending(id string) int {
	i := c.find(KindQuestion, id, 0)
	if i >= 0 && !c.Items[i].Open {
		return -1
	}
	return i
}

func (c *Chat) ask(e Event) int {
	it := Item{Kind: KindQuestion, ID: e.ID, Question: e.Question, Open: true}
	if i := c.pending(e.ID); i >= 0 {
		it.Began = c.Items[i].Began // it waits since it was first asked
		c.Items[i] = it
		return i
	}
	return c.add(it)
}

func (c *Chat) answer(e Event, at time.Time) int {
	i := c.pending(e.ID)
	if i < 0 {
		return len(c.Items)
	}
	c.Items[i].Open, c.Items[i].Answer = false, e.Answer
	if e.Answer == nil || !e.Answer.Cancelled {
		c.Items[i].Ended = at
	}
	return i
}

func (c *Chat) spend(s *Spend) {
	if s == nil {
		return
	}
	c.Usage.add(*s)
	c.Cache.add(*s)
	if s.Review {
		var reviewing Spend // a new one: snapshots share the old one
		if c.Reviewing != nil {
			reviewing = *c.Reviewing
		}
		reviewing.add(*s)
		c.Reviewing = &reviewing
	}
}

// add adds what a call or a sum of them spent.
func (u *Spend) add(s Spend) {
	// what is shown as partial is the money: a count of tokens that was not
	// reported, as that of the cache by some providers, leaves it whole
	// what a plan covers has no price to be missing
	u.Partial = u.Partial || s.Partial || s.Cost == nil && !s.Plan
	u.Estimated = u.Estimated || s.Estimated
	u.Plan = s.Plan
	u.Input = plus(u.Input, s.Input)
	u.Output = plus(u.Output, s.Output)
	u.CacheRead = plus(u.CacheRead, s.CacheRead)
	u.CacheWrite = plus(u.CacheWrite, s.CacheWrite)
	u.Cost = plus(u.Cost, s.Cost)
}

// CacheUse is what was sent to the models over the conversation and how much of
// it came from the cache; nil if it was not reported.
type CacheUse struct {
	Sent   *int `json:"sent,omitempty"`
	Cached *int `json:"cached,omitempty"`
	// Partial: some call did not report the cache, so what came from it is at
	// least that much.
	Partial bool `json:"partial,omitempty"`
}

func (c *CacheUse) add(s Spend) {
	// the input of a call is what did not go through the cache
	c.Sent = plus(plus(plus(c.Sent, s.Input), s.CacheRead), s.CacheWrite)
	c.Cached = plus(c.Cached, s.CacheRead)
	c.Partial = c.Partial || s.CacheRead == nil
}

// plus adds what was reported. It gives a new value: snapshots share the old one.
func plus[T int | float64](total, part *T) *T {
	if part == nil {
		return total
	}
	sum := *part
	if total != nil {
		sum += *total
	}
	return &sum
}

// end closes the turn: nothing stays open and no question stays pending.
func (c *Chat) end(e Event, at time.Time) int {
	// a turn that was cut is closed when the session is opened again: that is
	// not when it ended
	if c.Turn.Running && e.Trouble != TroubleCut {
		c.Turn.Ended = at
	}
	c.Turn.Running, c.Turn.Result, c.Turn.Error = false, e.Result, e.Text
	c.Turn.Trouble = e.Trouble
	c.Retry, c.Compacting = nil, false
	first := len(c.Items)
	for i := range c.Items {
		it := &c.Items[i]
		if !it.Open {
			continue
		}
		it.Open = false
		it.Cancelled = it.Kind == KindTool || it.Kind == KindQuestion
		first = min(first, i)
	}
	return first
}
