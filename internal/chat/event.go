package chat

import "encoding/json"

// Type says what an Event reports.
type Type string

// The event types.
const (
	TurnStarted Type = "turn_started"
	TurnEnded   Type = "turn_ended" // Result, and Text with the error if it failed
	User        Type = "user"
	Text        Type = "text"         // Delta appends, Text replaces
	Thinking    Type = "thinking"     // Delta appends, Text replaces
	ToolStarted Type = "tool_started" // Tool, Input
	ToolOutput  Type = "tool_output"  // Delta appends, Text replaces
	ToolEnded   Type = "tool_ended"   // Failed, and Text with the final output
	Question    Type = "question"
	Answered    Type = "answered"
	Queue       Type = "queue"
	Usage       Type = "usage"
	Retry       Type = "retry" // a nil Retry means the retrying is over
	Compacting  Type = "compacting"
	Compacted   Type = "compacted" // Text with the summary; Failed if there is none
	Notice      Type = "notice"
	Model       Type = "model"
	Effort      Type = "effort"
	Session     Type = "session" // Session
)

// Result is how a turn ended.
type Result string

// The results of a turn.
const (
	Done    Result = "done"
	Stopped Result = "stopped"
	Failed  Result = "failed"
)

// Event is one thing that happened in a conversation. Type says which of the
// other fields are meaningful.
type Event struct {
	Type Type `json:"type"`
	// ID names a block, a tool or a question. Engines repeat block ids
	// from one turn to the next.
	ID       string          `json:"id,omitempty"`
	Delta    string          `json:"delta,omitempty"`
	Text     string          `json:"text,omitempty"`
	Result   Result          `json:"result,omitempty"`
	Tool     string          `json:"tool,omitempty"`
	Input    json.RawMessage `json:"input,omitempty"`
	Failed   bool            `json:"failed,omitempty"`
	Level    string          `json:"level,omitempty"` // of a notice
	Question *Ask            `json:"question,omitempty"`
	Answer   *Answer         `json:"answer,omitempty"`
	Queue    *Pending        `json:"queue,omitempty"`
	Usage    *Spend          `json:"usage,omitempty"`
	Retry    *Attempt        `json:"retry,omitempty"`
	Model    string          `json:"model,omitempty"`
	Effort   string          `json:"effort,omitempty"`
	// Session is what the engine goes on with this conversation by. It means
	// nothing to anyone else.
	Session string `json:"session,omitempty"`
}

// AskKind is the shape of the answer a question expects.
type AskKind string

// The kinds of question.
const (
	AskSelect  AskKind = "select"
	AskConfirm AskKind = "confirm"
	AskInput   AskKind = "input"
	AskEditor  AskKind = "editor"
)

// Ask is a question the engine puts to the person.
type Ask struct {
	Kind        AskKind  `json:"kind"`
	Title       string   `json:"title,omitempty"`
	Message     string   `json:"message,omitempty"`
	Options     []string `json:"options,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Prefill     string   `json:"prefill,omitempty"`
	TimeoutMS   int      `json:"timeout_ms,omitempty"` // 0 waits forever
}

// Answer is the reply to a question.
type Answer struct {
	Value     string `json:"value,omitempty"`
	Confirmed bool   `json:"confirmed,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// Pending is what waits in the engine's queue.
type Pending struct {
	Steering []string `json:"steering,omitempty"`
	FollowUp []string `json:"follow_up,omitempty"`
}

// Spend is the tokens and money of one or more model calls.
type Spend struct {
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cache_read"`
	CacheWrite int     `json:"cache_write"`
	Cost       float64 `json:"cost"`
}

// Attempt is a retry the engine is waiting on.
type Attempt struct {
	Number  int    `json:"number"`
	Max     int    `json:"max,omitempty"`
	DelayMS int    `json:"delay_ms,omitempty"`
	Error   string `json:"error,omitempty"`
}
