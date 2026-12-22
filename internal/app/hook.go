package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/ask"
	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// permissionModeAuto is the one permission mode where a rewritten input with no decision gets refused.
const permissionModeAuto = "auto"

// Neutral names of the host's own events and tools; the adapter translates them both ways.
const (
	// EventTurnEnd is the main thread about to stop; EventAgentStop is a subagent that stopped.
	EventTurnEnd   = "TurnEnd"
	EventAgentStop = "AgentStop"
	// ToolAskUser is the tool that asks the user questions.
	ToolAskUser = "AskUser"
)

// HookEvent is a host hook call, already decoded by an adapter.
type HookEvent struct {
	// PermissionMode is the host's permission mode as sent (Claude Code: default, plan, acceptEdits,
	// auto, dontAsk, bypassPermissions); empty when the host did not send it.
	PermissionMode string
	Name           string
	Tool           string
	SessionID      string
	Cwd            string
	TranscriptPath string
	// Command is tool_input.command; HasCommand is false when it is missing or not a string.
	Command    string
	HasCommand bool
	ProjectDir string
	// ToolInput is the raw tool_input, opaque to the use cases: the adapter uses it to build updatedInput.
	ToolInput json.RawMessage
	// AgentID and AgentType are set only when the hook runs inside a subagent.
	AgentID   string
	AgentType string
	// AgentRole is AgentType as an nxy role; empty when the agent is not nxy's.
	AgentRole string
	// AgentResult is the last message of the subagent that stopped (SubagentStop).
	AgentResult string
	// AgentTranscript is the subagent's own transcript file (SubagentStop).
	AgentTranscript string
	// Prompt is the user's prompt (UserPromptSubmit); Source is SessionStart's source.
	Prompt string
	// PromptFromAgent is true when the prompt was not typed by the user (subagent hand-back, notification).
	PromptFromAgent bool
	// HandBackAgent is the id of the agent whose hand-back or task-notification the prompt is.
	HandBackAgent string
	Source        string
	ToolUseID     string
	// Subagent is the nxy role of tool_input.subagent_type (empty when not nxy's) and AgentPrompt is
	// tool_input.prompt of Agent/Task.
	Subagent    string
	AgentPrompt string
	// AgentModel and AgentEffort are tool_input.model / effort of the dispatch, when it carries them.
	AgentModel  string
	AgentEffort string
	// Skill is the nxy skill of tool_input.skill of the Skill tool; empty when not nxy's.
	Skill string
	// SkillArgs is tool_input.args of the Skill tool.
	SkillArgs string
	// FilePath is tool_input.file_path (or notebook_path).
	FilePath string
	// Questions are the AskUserQuestion question texts; InputHasAnswers is true when
	// the tool_input already carries answers put there by the model.
	Questions       []string
	InputHasAnswers bool
	// Answers maps question to the user's answer (PostToolUse AskUserQuestion).
	Answers map[string]string
	// AgentAsync is true on PostToolUse Agent/Task when the agent was launched in the background.
	AgentAsync bool
	// StopHookActive is Stop's stop_hook_active: a Stop hook already kept the model going this turn.
	StopHookActive bool
	// AsyncAgentID is the agentId of the background agent in that tool_response, when it carries one.
	AsyncAgentID string
	// Reason is SessionEnd's reason (clear, logout, other...).
	Reason string
	// ToolResponse is the raw tool_response of PostToolUse Bash/PowerShell: {stdout, stderr} or an old string.
	ToolResponse json.RawMessage
}

// AskOption is one option of a question nxy asks the user.
type AskOption struct {
	Label       string
	Description string
}

// AskSpec is a question the main thread has to put to the user (AskUserQuestion).
type AskSpec struct {
	Question    string
	Header      string
	MultiSelect bool
	Options     []AskOption
	// More are further questions asked in the same AskUserQuestion call.
	More []AskSpec
	// After replaces the default tail of the instruction ("carry on with their message").
	After string
}

// Next is the step the main thread has to take; the host adapter words it.
type Next struct {
	Feature domain.Feature
	Note    string
	// Exe is the path of the nxy binary, for the commands the adapter writes.
	Exe string
}

// CommandRewrite asks the host to run Command instead of the original; Allow also pre-approves it.
type CommandRewrite struct {
	Command string
	Allow   bool
}

// HookResponse is what a hook answers. The zero value says nothing.
type HookResponse struct {
	Rewrite *CommandRewrite
	// Deny is the reason to refuse the call or prompt; empty means no.
	Deny string
	// AllowReason pre-approves the call (PreToolUse) with this reason; empty means no decision.
	AllowReason string
	// Prompt replaces tool_input.prompt (PreToolUse Agent), keeping the rest of the input.
	Prompt string
	// Model and Effort set tool_input.model / effort (PreToolUse Agent) from the config's role table.
	Model  string
	Effort string
	// Foreground sets run_in_background to false (PreToolUse Agent).
	Foreground bool
	// Next is the instruction for the main thread.
	Next *Next
	// Notice is shown to the user.
	Notice string
	// Context is a plain line for the main thread, with no step attached.
	Context string
	// Ask is a question for the main thread to ask the user before anything else.
	Ask *AskSpec
	// Block keeps the main thread from stopping (Stop), with this instruction as the reason.
	Block string
	// Title sets the terminal title: a decision of nxy is pending, or the title goes back to the host's.
	Title Title
}

// Title is a change of the terminal title the host is asked to make.
type Title int

const (
	TitleNone Title = iota
	// TitlePending says a question of nxy is waiting for the user.
	TitlePending
	// TitleRestore gives the title back to the host.
	TitleRestore
)

// HandBackWait sets how long a hand-back waits for the SubagentStop of its agent; zero values mean
// 200 ms and 5 s.
type HandBackWait struct {
	Every time.Duration
	Max   time.Duration
}

func (w HandBackWait) every() time.Duration {
	if w.Every <= 0 {
		return 200 * time.Millisecond
	}
	return w.Every
}

func (w HandBackWait) max() time.Duration {
	if w.Max <= 0 {
		return 5 * time.Second
	}
	return w.Max
}

// Hooks answers hook events with the ports it was given.
type Hooks struct {
	// Names are the host's prefixes for the texts that name commands and agents.
	Names       HostNames
	Config      FilterConfig
	Engine      FilterEngine
	Permissions PermissionRules
	// Roles gives the model and effort the user chose per role; nil leaves every role as its frontmatter.
	Roles Roles
	// Pause says whether to ask between batches (batches.pause); nil is off.
	Pause BatchPause
	// Propose says whether to ask the branch on approval (branch.propose); nil is on.
	Propose BranchPropose
	// RiskPaths gives route.riskPaths; nil raises nothing from the diff paths.
	RiskPaths RiskPaths
	// Store, Repos, Legacy and Viewer serve the feature flow; a nil Store answers nothing there.
	Store  Store
	Repos  Repos
	Legacy Legacy
	Viewer Viewer
	// Shell runs the Accept command of a batch.
	Shell Shell
	// Format checks the Go files a green batch changed; nil skips the check.
	Format Formatter
	// Files serves the Bash write parser; nil reads paths as they are.
	Files Files
	// Ignored lets the main thread write what git ignores while a feature is active; nil means
	// nothing is ignored, so the gate stops as it always did.
	Ignored IgnoreCheck
	// Exe is the path of the nxy binary, with forward slashes.
	Exe string
	// ForwardedFrom is the version of the older binary that handed this call over; empty when none did.
	ForwardedFrom string
	// Changes, Graph, Runners and Trees serve `nxy affected`; nil ones degrade to plan paths,
	// no graph, the embedded table and no files.
	Changes Changes
	Graph   TestGraph
	Runners Runners
	Trees   FileTrees
	// Lenses, Diffs, ReviewLog and ReviewFiles serve the review; nil ones degrade to the embedded
	// lenses only, no diff, no record and no review document.
	Lenses      Lenses
	Diffs       Diffs
	ReviewLog   ReviewLog
	ReviewFiles ReviewFiles
	// Docs finds the docs a finished feature changes; nil means there are none to look for.
	Docs Docs
	// Branches runs the git of the branch step; nil means no branch is made (the feature works where it is).
	Branches Branches
	// NoteBranches marks the notes whose branch is gone or merged, so the question lists them last (nil = never).
	NoteBranches NoteBranches
	// Memory serves the repo memory inside the flow; nil means no memory: everything that uses it is skipped.
	Memory FlowMemory
	// Sessions keeps the per-session hook state; nil means no notes question, no chaining.
	Sessions Sessions
	// Bootstrap keeps the first-rules bootstrap per repo; nil means it is never offered.
	Bootstrap Bootstrap
	// Gate and Context serve the write and read gates; nil means the gate does not act.
	Gate    Gate
	Context ContextMeter
	// Clock gives the time for notes and sessions; nil means the system clock.
	Clock Clock
	// LegacyData and LegacyStore import what the 1.x knows of the repo at SessionStart; either nil
	// means no import.
	LegacyData  LegacyData
	LegacyStore LegacyStore
	// AgentFiles and Runs record what each subagent cost at SubagentStop; either nil means no record.
	AgentFiles AgentFiles
	Runs       AgentRuns
	// LensRunner, ReviewEngine and RoleDefaults serve the isolated reviewer; nil means the engine agent.
	LensRunner   LensRunner
	ReviewEngine ReviewEngine
	RoleDefaults RoleDefaults
	// HandBackWait is how the hand-back of a background agent waits for its SubagentStop.
	HandBackWait HandBackWait
	// D2 tries the d2 of the design before it is saved; nil tests nothing.
	D2 D2Check
	// Probe tests that the commands of each Accept exist before the plan is saved; nil tests nothing.
	Probe CommandProbe
}

// Handle answers a hook event, one use case per event/tool.
func (h Hooks) Handle(ctx context.Context, ev HookEvent) HookResponse {
	answeredNxy := ev.Name == "PostToolUse" && ev.Tool == ToolAskUser && h.askedByNxy(ctx, ev)
	resp := h.handle(ctx, ev)
	if resp.Next != nil {
		resp.Next.Exe = h.Exe
	}
	if ev.Name != "PreToolUse" && resp.Next != nil {
		if a, ok := ask.For(resp.Next.Feature); ok && len(a.Questions) > 0 {
			resp.Title = TitlePending
		}
	}
	if answeredNxy && resp.Title == TitleNone {
		resp.Title = TitleRestore
	}
	return resp
}

// askedByNxy is true when some question of the AskUserQuestion call is one of the active feature's.
func (h Hooks) askedByNxy(ctx context.Context, ev HookEvent) bool {
	if ev.AgentID != "" || h.Store == nil {
		return false
	}
	f, ok := h.activeFeature(ctx, ev)
	if !ok {
		return false
	}
	for _, q := range ev.Questions {
		if isNxyQuestion(f, q) {
			return true
		}
	}
	return false
}

// handlePrompt is the UserPromptSubmit flow once the bootstrap's typed answer is ruled out.
func (h Hooks) handlePrompt(ctx context.Context, ev HookEvent) HookResponse {
	return h.withReopened(ctx, ev, h.handlePromptFlow(ctx, ev))
}

func (h Hooks) handlePromptFlow(ctx context.Context, ev HookEvent) HookResponse {
	if r, ok := h.awaitHandBack(ctx, ev); ok {
		return r
	}
	if r, ok := h.firstPromptNotes(ctx, ev); ok {
		return r
	}
	if r, ok := h.changeNote(ctx, ev); ok {
		return h.withRuleHint(ctx, ev, h.deliverPending(ctx, ev, r))
	}
	if r, ok := h.adoptCommand(ctx, ev); ok {
		return r
	}
	if r, ok := h.changeCommand(ctx, ev); ok {
		return h.withRuleHint(ctx, ev, h.deliverPending(ctx, ev, r))
	}
	if r, ok := h.typedApproval(ctx, ev); ok {
		return h.withRuleHint(ctx, ev, h.deliverPending(ctx, ev, r))
	}
	h.designRef(ctx, ev)
	return h.withRuleHint(ctx, ev, h.deliverPending(ctx, ev, h.startFeature(ctx, ev)))
}

func (h Hooks) handle(ctx context.Context, ev HookEvent) HookResponse {
	switch {
	case ev.Name == "PreToolUse" && (ev.Tool == "Bash" || ev.Tool == "PowerShell"):
		return h.preToolBash(ctx, ev)
	case ev.Name == "PostToolUse" && (ev.Tool == "Bash" || ev.Tool == "PowerShell"):
		h.postToolBash(ctx, ev)
		return h.deliverPending(ctx, ev, HookResponse{})
	case ev.Name == "PreToolUse" && (ev.Tool == "Grep" || ev.Tool == "Glob"):
		return h.preToolSearch(ctx, ev)
	case ev.Name == "PreToolUse" && ev.Tool == "Skill":
		return h.preToolSkill(ctx, ev)
	case ev.Name == "PreToolUse" && isAgentTool(ev.Tool):
		return h.preToolAgent(ctx, ev)
	case ev.Name == "PostToolUse" && isAgentTool(ev.Tool):
		if r, ok := h.bootstrapScoutDone(ctx, ev); ok {
			return h.deliverPending(ctx, ev, r)
		}
		return h.deliverPending(ctx, ev, h.postToolAgent(ctx, ev))
	case ev.Name == "UserPromptSubmit":
		h.markPrompt(ctx, ev)
		r, ok, again := h.bootstrapTextAnswer(ctx, ev)
		if ok {
			return r
		}
		if again != nil {
			r := h.handlePrompt(ctx, ev)
			if r.Ask == nil {
				r.Ask = again.Ask
			}
			return r
		}
		return h.handlePrompt(ctx, ev)
	case ev.Name == "PreToolUse" && ev.Tool == ToolAskUser:
		return h.preToolAskUser(ctx, ev)
	case ev.Name == "PostToolUse" && ev.Tool == ToolAskUser:
		return h.deliverPending(ctx, ev, h.postToolAskUser(ctx, ev))
	case ev.Name == "PreToolUse" && isEditTool(ev.Tool):
		return h.preToolEdit(ctx, ev)
	case ev.Name == "SessionStart":
		return h.deliverPending(ctx, ev, h.sessionStart(ctx, ev))
	case ev.Name == "SessionEnd":
		return h.sessionEnd(ctx, ev)
	case ev.Name == EventAgentStop:
		return h.subagentStop(ctx, ev)
	case ev.Name == EventTurnEnd:
		r := h.deliverPending(ctx, ev, HookResponse{})
		if r.Next == nil && ev.AgentID == "" && !ev.StopHookActive && h.Bootstrap != nil && h.Repos != nil {
			_, repo := h.bootstrapRepo(ev)
			if st, ok, err := h.Bootstrap.Bootstrap(ctx, repo); err == nil && ok && st.Status == bootstrapConfirming {
				if a, ok := bootstrapAsk(st); ok {
					return a
				}
			}
		}
		if r.Next == nil {
			if n, ok := h.stopNote(ctx, ev); ok {
				return n
			}
		}
		return r
	}
	return HookResponse{}
}
