package chat

import (
	"encoding/json"
	"time"
)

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
	// ToolReviewed: a review let the tool of that ID run.
	ToolReviewed Type = "tool_reviewed"
	Question     Type = "question"
	Answered     Type = "answered"
	Queue        Type = "queue"
	Usage        Type = "usage"
	Retry        Type = "retry" // a nil Retry means the retrying is over
	Compacting   Type = "compacting"
	Compacted    Type = "compacted" // Text with the summary; Failed if there is none
	Notice       Type = "notice"
	Model        Type = "model"
	Effort       Type = "effort"
	Session      Type = "session" // Session
	Context      Type = "context" // Context
	// Briefed says with what text the engine was launched, in Text: what the
	// chat knows from the start.
	Briefed Type = "briefed"
	Tasks   Type = "tasks"  // Tasks, the whole list
	Limits  Type = "limits" // Limits, the last ones of the plan
)

// NearLimit is the used part of a limit of the plan, in percent, from which it
// is close.
const NearLimit = 80

// The windows of the limits of a plan.
const (
	WindowFiveHours = "five_hour"
	WindowWeek      = "seven_day"
)

// LimitWindow is how much of a limit is used until it renews. A nil field was
// not reported, or made no sense.
type LimitWindow struct {
	Window  string     `json:"window"`
	Percent *int       `json:"percent,omitempty"`
	Resets  *time.Time `json:"resets,omitempty"`
}

// PlanLimits are the limits of the plan of a provider, as it told them.
type PlanLimits struct {
	Provider string        `json:"provider"`
	Windows  []LimitWindow `json:"windows,omitempty"`
}

// TaskState is how far a task is.
type TaskState string

// The states of a task.
const (
	TaskPending TaskState = "pending"
	TaskActive  TaskState = "in_progress"
	TaskDone    TaskState = "done"
)

// Task is one of the things the model says it has to do.
type Task struct {
	Text  string    `json:"text"`
	State TaskState `json:"state"`
}

// Result is how a turn ended.
type Result string

// The results of a turn.
const (
	Done    Result = "done"
	Stopped Result = "stopped"
	Failed  Result = "failed"
)

// Trouble is the kind of a failure, whoever the provider.
type Trouble string

// The kinds of failure.
const (
	TroubleLimit   Trouble = "limit"    // of use: quota, rate or money
	TroubleLogin   Trouble = "login"    // missing, wrong or expired credentials
	TroubleServer  Trouble = "server"   // the provider failed
	TroubleCut     Trouble = "cut"      // the connection or the engine was lost
	TroubleTooLong Trouble = "too_long" // the conversation or the answer does not fit
	TroubleCredits Trouble = "credits"  // the model asks for them, or for usage paid apart
	TroubleOther   Trouble = "other"
)

// Problem is an error that knows its kind, to be found with errors.As.
type Problem struct {
	Trouble Trouble
	Err     error
}

func (p *Problem) Error() string { return p.Err.Error() }

// Unwrap gives the cause.
func (p *Problem) Unwrap() error { return p.Err }

// Action is what a tool does, whatever the engine calls it. An empty one is of
// a tool of another kind, or of a conversation saved before it was told.
type Action string

// What a tool does.
const (
	ActionRead   Action = "read"
	ActionSearch Action = "search"
	ActionEdit   Action = "edit"
	ActionRun    Action = "run"
	ActionNote   Action = "note"   // it saves something in the memory
	ActionLocate Action = "locate" // it finds where something is in the code
	// ActionWebSearch searches the web and ActionWebRead reads a page of it.
	ActionWebSearch Action = "web_search"
	ActionWebRead   Action = "web_read"
)

// WebReason is why a tool of the web could not.
type WebReason string

// The reasons that are told apart.
const (
	WebOffline WebReason = "offline" // there is no connection
	WebLimit   WebReason = "limit"   // the searcher takes no more searches for now
	WebLocal   WebReason = "local"   // the address is of this PC or of the local network
)

// Page is a page of the web.
type Page struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// Web is what a tool of the web did, as far as it is known.
type Web struct {
	Searcher string `json:"searcher,omitempty"` // the name of each one a search went to
	Pages    []Page `json:"pages,omitempty"`    // those a search found or that were read
	Found    *int   `json:"found,omitempty"`    // how many pages a search found; nil if not known
	// Part of Parts is the piece that was read of a long page; 0 if it came whole
	// or it cannot be told.
	Part   int       `json:"part,omitempty"`
	Parts  int       `json:"parts,omitempty"`
	Reason WebReason `json:"reason,omitempty"` // empty if it could, or if it is not known why not
	// Fixed says a search went to a fixed searcher: it does not go to another.
	Fixed bool `json:"fixed,omitempty"`
}

// Lines is how many lines an edit added and removed.
type Lines struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// Sign is what an edit did with a line.
type Sign string

// What a line of an edit can be. ChangeCut stands for lines that are left out,
// and has neither number nor text.
const (
	ChangeAdded   Sign = "+"
	ChangeRemoved Sign = "-"
	ChangeKept    Sign = " "
	ChangeCut     Sign = "…"
)

// Change is one line shown of an edit. Number is that of the file as it was for
// a removed or kept line, and as it is left for an added one.
type Change struct {
	Sign   Sign   `json:"sign"`
	Number int    `json:"number,omitempty"`
	Text   string `json:"text,omitempty"`
}

// Picture is what is saved of an image of a message: never its data.
type Picture struct {
	Name   string `json:"name,omitempty"` // empty if it came from no file
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Image is an image that goes with a message, as the model is given it. It is
// not saved: its Picture is.
type Image struct {
	Picture
	Type string // the media type of Data
	Data []byte
	// WasWidth and WasHeight are the size it had before being shrunk; 0 if it
	// was not.
	WasWidth, WasHeight int
}

// Event is one thing that happened in a conversation. Type says which of the
// other fields are meaningful.
type Event struct {
	Type Type `json:"type"`
	// ID names a block, a tool or a question. Engines repeat block ids
	// from one turn to the next.
	ID      string          `json:"id,omitempty"`
	Delta   string          `json:"delta,omitempty"`
	Text    string          `json:"text,omitempty"`
	Result  Result          `json:"result,omitempty"`
	Trouble Trouble         `json:"trouble,omitempty"` // of a failed turn or a rejected message
	Tool    string          `json:"tool,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Failed  bool            `json:"failed,omitempty"`
	Blocked bool            `json:"blocked,omitempty"` // of a tool that ended: nxy did not let it run
	Action  Action          `json:"action,omitempty"`  // of a tool that started
	Lines   *Lines          `json:"lines,omitempty"`   // of an edit that ended; nil if not counted
	Changes []Change        `json:"changes,omitempty"` // of an edit that ended; none if not told
	// Count is the lines a tool that ended read, or the results of its search;
	// nil if not known.
	Count    *int     `json:"count,omitempty"`
	Web      *Web     `json:"web,omitempty"`   // of a tool of the web that ended
	Level    string   `json:"level,omitempty"` // of a notice
	Question *Ask     `json:"question,omitempty"`
	Answer   *Answer  `json:"answer,omitempty"`
	Queue    *Pending `json:"queue,omitempty"`
	Usage    *Spend   `json:"usage,omitempty"`
	Retry    *Attempt `json:"retry,omitempty"`
	Model    string   `json:"model,omitempty"`
	Effort   string   `json:"effort,omitempty"`
	// Session is what the engine goes on with this conversation by. It means
	// nothing to anyone else.
	Session string      `json:"session,omitempty"`
	Context *ContextUse `json:"context,omitempty"`
	// Images are those of a message of the person, in the order of their tags.
	Images []Picture `json:"images,omitempty"`
	// Person is, of a message that left nxy, what the person wrote: the Text may
	// be what the engine made of it. It is empty in one an extension put in.
	Person string `json:"person,omitempty"`
	Tasks  []Task `json:"tasks,omitempty"` // the list as it is now
	// Output is of a command that ended and whose output the model got trimmed:
	// Text has the whole of it. Nil if it was not trimmed.
	Output *Output `json:"output,omitempty"`
	// Places are those a search of places that ended found.
	Places []Place     `json:"places,omitempty"`
	Limits *PlanLimits `json:"limits,omitempty"`
}

// Place is somewhere in the code: the file, the line and what there is there.
type Place struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	What string `json:"what,omitempty"`
}

// Output counts the lines of an output the model did not get whole.
type Output struct {
	// ID is what the engine keeps the whole of it by; empty in those saved before.
	ID    string `json:"id,omitempty"`
	Total int    `json:"total"`
	Read  int    `json:"read"`
	// Shown are the lines that tell the most.
	Shown []string `json:"shown,omitempty"`
}

// Kept is the whole of an output the model did not get whole.
type Kept struct {
	ID   string
	Text string
}

// ContextUse is how full the conversation is, in tokens. A nil field is not
// known, which is not the same as 0.
type ContextUse struct {
	Used   *int `json:"used,omitempty"`
	Window *int `json:"window,omitempty"` // the most the model takes
	// Limit is from how many the engine sums up the conversation by itself; nil
	// if it is not known or it does not.
	Limit *int `json:"limit,omitempty"`
}

// ModelInfo is a model the engine has configured.
type ModelInfo struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Window   *int   `json:"window,omitempty"` // nil if not known
	// Efforts are the thinking levels it has, lowest first; none if not known.
	Efforts []string `json:"efforts,omitempty"`
	// Images says if it sees images; nil if not known.
	Images *bool `json:"images,omitempty"`
}

// CommandInfo is a command the engine takes in a message, without the /.
type CommandInfo struct {
	Name  string `json:"name"`
	About string `json:"about,omitempty"` // what it does; empty if not told
}

// Provider is a model service of the engine that can be signed in to.
type Provider struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Ready bool       `json:"ready"`
	Ways  []LoginWay `json:"ways"` // the preferred one first
	// Install says that something has to be installed before it can be used.
	Install bool `json:"install,omitempty"`
}

// LoginWay is a way to sign in to a provider.
type LoginWay string

// The ways to sign in: with an account, opening the browser or not, or with a
// key.
const (
	LoginBrowser   LoginWay = "browser"
	LoginNoBrowser LoginWay = "no_browser"
	LoginKey       LoginWay = "key"
)

// AskKind is the shape of the answer a question expects.
type AskKind string

// The kinds of question.
const (
	AskSelect  AskKind = "select"
	AskConfirm AskKind = "confirm"
	AskInput   AskKind = "input"
	AskEditor  AskKind = "editor"
	// AskPermission asks to use a tool: Answer it with Confirmed, with Always
	// for a yes that lasts the conversation, or with the reason of a no in Value.
	AskPermission AskKind = "permission"
	// AskStuck says a step is being repeated and asks how to go on: Answer it
	// with Confirmed to let it run, with what to try in Value, or cancel it.
	AskStuck AskKind = "stuck"
)

// Ask is a question the engine puts to the person.
type Ask struct {
	Kind    AskKind  `json:"kind"`
	Title   string   `json:"title,omitempty"`
	Message string   `json:"message,omitempty"`
	Options []string `json:"options,omitempty"`
	// About says something of each option, in the same order. With Own an
	// answer that is not one of the Options is taken too.
	About       []string `json:"about,omitempty"`
	Own         bool     `json:"own,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Prefill     string   `json:"prefill,omitempty"`
	TimeoutMS   int      `json:"timeout_ms,omitempty"` // 0 waits forever
	// Tool is the ID of the tool call a permission is asked for; Title is then
	// the name of the tool and Message what it is going to do.
	Tool string `json:"tool,omitempty"`
	// Covers is what a yes for the whole conversation to a permission allows,
	// and File the whole path of the file an edit is going to change.
	Covers Covers `json:"covers,omitempty"`
	File   string `json:"file,omitempty"`
	// Site are the hosts whose pages a permission to read them is for.
	Site string `json:"site,omitempty"`
	// Secret is the file with keys that the command of a permission names.
	Secret string `json:"secret,omitempty"`
	// Harm is what the command of a permission destroys; such a one is only
	// allowed once.
	Harm Harm `json:"harm,omitempty"`
	// Risk is why a command or an edit is asked about, apart from Harm and
	// Secret.
	Risk Risk `json:"risk,omitempty"`
	// Times is how many times the step of an AskStuck ended the same way, and
	// Failed says it was failing. Title and Message are then those of the step.
	Times  int  `json:"times,omitempty"`
	Failed bool `json:"failed,omitempty"`
	// Search is of a permission to search the web. With a Covers of once it
	// cannot be told where the search goes, and there is no yes for good.
	Search *Search `json:"search,omitempty"`
	// Review is why the review of an action leaves it to the person, nil for a
	// permission no review asked about.
	Review *Review `json:"review,omitempty"`
}

// Review is what the review of an action said instead of a yes.
type Review struct {
	Reason string `json:"reason,omitempty"`
	// Failed says the action could not be reviewed, and Reason why.
	Failed bool `json:"failed,omitempty"`
}

// Search is what a search of the web would do. It never holds a key.
type Search struct {
	Query string `json:"query,omitempty"` // one by line, if several
	// Searcher and Site are those it goes to, empty if not known.
	Searcher string `json:"searcher,omitempty"`
	Site     string `json:"site,omitempty"`
	// Key and Account say it is used with a key or an account of the person.
	Key     bool `json:"key,omitempty"`
	Account bool `json:"account,omitempty"`
	// Reuses says the searcher may use what is searched.
	Reuses bool `json:"reuses,omitempty"`
	// Fixed says that if it fails the search goes to no other.
	Fixed bool `json:"fixed,omitempty"`
}

// Harm is what a command destroys.
type Harm string

// The kinds of harm.
const (
	HarmDelete    Harm = "delete"
	HarmOverwrite Harm = "overwrite"
	HarmDiscard   Harm = "discard" // work of git
	HarmUnknown   Harm = "unknown" // what it runs cannot be told
)

// Risk is what a call may do that the person is asked about.
type Risk string

// The kinds of risk.
const (
	RiskPublish    Risk = "publish"    // a package is published
	RiskDownloaded Risk = "downloaded" // runs what was downloaded from the internet
	RiskOutside    Risk = "outside"    // writes out of the folder of the conversation
	RiskServer     Risk = "server"     // changes a server or production
	RiskPush       Risk = "push"       // git push
	RiskRebase     Risk = "rebase"     // git rebase
	RiskRequest    Risk = "pr"         // a pull request is opened or merged
	RiskUnclear    Risk = "unclear"    // what it runs cannot be understood
)

// Covers is how far a yes for the whole conversation reaches.
type Covers string

// What a yes for the whole conversation can cover.
const (
	CoversProject Covers = "project" // every edit in the folder of the conversation
	CoversFile    Covers = "file"    // only the edits of File, out of that folder
	CoversCommand Covers = "command" // only the same command
	CoversCall    Covers = "call"    // only the same tool with the same input
	CoversSite    Covers = "site"    // the pages of Site
	CoversOnce    Covers = "once"    // nothing: it cannot be told what would be allowed
)

// Answer is the reply to a question.
type Answer struct {
	Value     string `json:"value,omitempty"`
	Confirmed *bool  `json:"confirmed,omitempty"` // nil if neither yes nor no
	Always    bool   `json:"always,omitempty"`    // of a permission
	Cancelled bool   `json:"cancelled,omitempty"`
}

// Said is one thing the person said in a conversation: a message, an answer to a
// question or a no.
type Said struct {
	Text string // written or chosen by them; "" for a no without a reason
	// About is what they answered or refused; "" for a message.
	About   string
	Refused bool
}

// Pending is what waits in the engine's queue.
type Pending struct {
	Steering []string `json:"steering,omitempty"`
	FollowUp []string `json:"follow_up,omitempty"`
}

// Spend is the tokens and money of one or more model calls. A nil field was not
// reported, which is not the same as 0.
type Spend struct {
	Input      *int     `json:"input,omitempty"`
	Output     *int     `json:"output,omitempty"`
	CacheRead  *int     `json:"cache_read,omitempty"`
	CacheWrite *int     `json:"cache_write,omitempty"`
	Cost       *float64 `json:"cost,omitempty"`
	// Partial: it is a sum and some part did not report its cost, so the Cost
	// there is at least that much.
	Partial bool `json:"partial,omitempty"`
	// Estimated: the provider did not tell the Cost, or that of some part of a
	// sum, and it was worked out from a known price.
	Estimated bool `json:"estimated,omitempty"`
	// Plan: a plan covers it, so it has no price. A sum says it of its last part.
	Plan bool `json:"plan,omitempty"`
	// Review: a review spent it.
	Review bool `json:"review,omitempty"`
	// Model is the one that was chosen and Responded the one that answered. A
	// sum has neither.
	Model     string `json:"model,omitempty"`
	Responded string `json:"responded,omitempty"`
}

// Attempt is a retry the engine is waiting on.
type Attempt struct {
	Number  int     `json:"number"`
	Max     int     `json:"max,omitempty"`
	DelayMS int     `json:"delay_ms,omitempty"`
	Error   string  `json:"error,omitempty"`
	Trouble Trouble `json:"trouble,omitempty"`
}
