package pi

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/filter"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// extensionSource is the extension of Pi that asks before a tool runs.
//
//go:embed extension/nxy.ts
var extensionSource []byte

const (
	permissionsCommand = "nxy-permissions" // the extension registers it
	permissionsTitle   = "nxy:permiso"     // of the input that asks for permission
	searchTitle        = "nxy:grep"        // of the input that sends what grep found
)

// wordsVar carries to the extension the texts it says by itself.
const wordsVar = "NXY_WORDS"

// extensionWords is the value of wordsVar in the language of w.
func extensionWords(w *words.Words) string {
	b, _ := json.Marshal(map[string]string{ // only strings: it cannot fail
		"asks":      w.Say("pi.extension.asks"),
		"denied":    w.Say("pi.permission.denied"),
		"unchecked": w.Say("pi.search.unchecked"),
		// of a tool of the memory that got no clear answer
		"unsaved":    w.Say("pi.memory.unanswered"),
		"unsearched": w.Say("pi.memory.unreached"),
		// of nxy_ask
		"unasked": w.Say("pi.ask.unanswered"),
		// of nxy_tasks
		"unlisted": w.Say("pi.tasks.unanswered"),
		// of nxy_output
		"unread": w.Say("pi.trim.unanswered"),
		// of nxy_locate
		"unlocated": w.Say("pi.places.unanswered"),
		// said before what a tool of the web brought
		"webData": w.Say("pi.web.data"),
	})
	return string(b)
}

// denied is the verdict of a no, with the reason the person gave, if any.
func denied(w *words.Words, reason string) verdict {
	if reason == "" {
		return verdict{Reason: w.Say("pi.permission.denied")}
	}
	return verdict{Reason: w.Say("pi.permission.denied_why", "reason", reason)}
}

// ErrNoPermissions is why a Session takes no message when Pi did not load the
// extension of permissions: without it every tool would run without asking.
var ErrNoPermissions = words.NewFault("pi.no_permissions")

// writeExtension leaves the extension in the folder of nxy and returns its path.
// The folder is named after the content, so two versions of nxy do not share a
// file.
func writeExtension(source []byte) (string, error) { return writeScript("nxy.ts", source) }

// writeScript is writeExtension for the file name of another extension of nxy.
func writeScript(name string, source []byte) (string, error) {
	home, err := platform.UserDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(source)
	path, err := filepath.Abs(filepath.Join(home, "pi", fmt.Sprintf("%x", sum[:6]), name))
	if err != nil {
		return "", err
	}
	written := func() bool {
		old, err := os.ReadFile(path)
		return err == nil && bytes.Equal(old, source)
	}
	if written() {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	// whole or not at all: another shell may be loading it right now
	if err := platform.WriteAtomic(path, source); err != nil && !written() {
		return "", err
	}
	return path, nil
}

// piCommand is what is read of a command as get_commands describes it.
type piCommand struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
}

func guarded(commands []piCommand) bool {
	return slices.ContainsFunc(commands, func(c piCommand) bool { return c.Name == permissionsCommand && c.Source == "extension" })
}

// unguarded gives up on a process that runs without the extension: nothing was
// sent to it yet, and nothing will.
func (s *Session) unguarded(why error) {
	err := noPermissions(why)
	text := s.opts.Words.Error(err)
	s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: text, Trouble: chat.TroubleOther})
	s.destroy()
	s.drop(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: text, Trouble: chat.TroubleOther}, err)
}

func noPermissions(why error) error {
	return &chat.Problem{Trouble: chat.TroubleOther, Err: explain(fmt.Errorf("%w: %w", ErrNoPermissions, why))}
}

// permissionRequest is what the extension puts in the placeholder of its input.
type permissionRequest struct {
	ID    string          `json:"id"` // of the tool call
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
	Dir   string          `json:"cwd"` // the folder Pi works in
	// Output is what grep found, to be checked before the model sees it.
	Output string `json:"output"`
	// Search is of a call that searches the web: the searchers it would go to
	// first.
	Search *searcherFound `json:"search"`
	// Web is what a tool of the web does; empty for any other.
	Web string `json:"web"`
	// About is the description of the tool.
	About string `json:"about"`
}

// verdict is what the extension gets back.
type verdict struct {
	Allow bool `json:"allow"`
	// Reason is the whole of what the model gets of a no.
	Reason string `json:"reason,omitempty"`
	// Review is, instead of a verdict, what is to be asked to the model first.
	Review *reviewOrder `json:"review,omitempty"`
}

// permission blocks the files with keys, answers what is free or the person
// already allowed, and asks them the rest.
func (s *Session) permission(r uiRequest) {
	var p permissionRequest
	// one that cannot be read is asked about, and is never already allowed
	read := json.Unmarshal([]byte(r.Placeholder), &p) == nil && p.Tool != ""
	if read {
		s.web.call(p)
		delete(s.underway, p.ID) // Pi repeats the ids of calls
	}
	// the tools of nxy open no file and run nothing: a rule and nxy_ask ask by
	// themselves
	if read && s.stopping == nil && (workTool(p.Tool) || s.opts.Memory != nil && memoryTool(p.Tool)) {
		s.decide(r.ID, verdict{Allow: true})
		return
	}
	if read {
		s.stuck.drop(p.ID)
		// before any yes, and without asking too
		why := ""
		var web *chat.Web
		switch {
		case reads(p.Tool) || editing(p.Tool):
			why = blockedWhy(s.opts.Words, s.folder(p.Dir), p.Tool, p.Input)
		case ofTheWeb(p):
			why, web = webBlocked(s.opts.Words, p)
		}
		// no mode nor yes lets a forced push run
		if command, ok := commandOf(p.Tool, p.Input); ok && why == "" && filter.Risks(command, s.folder(p.Dir), onDisk).Forced {
			why = s.opts.Words.Say("pi.blocked.forced")
		}
		if why != "" {
			s.decide(r.ID, s.block(p.ID, why, web))
			return
		}
		// before the permission, and without asking too
		if again, ok := s.stuck.repeating(p); ok && s.stopping == nil {
			s.askStuck(r.ID, p, again)
			return
		}
	}
	s.consult(r.ID, p, read)
}

// block is the no of nxy itself to a call, kept to be told when it ends.
func (s *Session) block(call, why string, web *chat.Web) verdict {
	if s.blocked == nil {
		s.blocked = map[string]*chat.Web{}
	}
	s.blocked[call] = web
	return verdict{Reason: why}
}

// letRun is the yes to a call, unless a name it reads leads here.
func (s *Session) letRun(p permissionRequest) verdict {
	if why, web := namedLocal(s.opts.Words, p); why != "" {
		return s.block(p.ID, why, web)
	}
	s.ran(p)
	return verdict{Allow: true}
}

// askStuck asks how to go on with a step that gets nowhere.
func (s *Session) askStuck(request string, p permissionRequest, r repeated) {
	message := string(p.Input)
	if command, ok := commandOf(p.Tool, p.Input); ok {
		message = command
	}
	// an id of its own: a yes goes on to the permission, which has that of Pi
	q := &question{id: request + ":stuck", kind: chat.AskStuck, call: p, request: request, times: r.times}
	s.open(q, chat.Ask{Kind: q.kind, Tool: p.ID, Title: p.Tool, Message: message, Times: r.times, Failed: r.failed})
}

// consult lets a call run if it is free or was allowed, and else asks the person.
func (s *Session) consult(request string, p permissionRequest, read bool) {
	// a search has its own yes, which also without asking is needed
	if read && searches(p) {
		s.searchConsent(request, p)
		return
	}
	if read && fetches(p) {
		s.fetchConsent(request, p)
		return
	}
	// what was already brought, and turning the tools on, reach nothing
	if read && s.stopping == nil && (p.Web == webStored || p.Web == webEnable) {
		s.ran(p)
		s.decide(request, verdict{Allow: true})
		return
	}
	// an output nxy kept is of a command that already ran, and a search of places
	// only reads, with what holds keys left out of what it finds
	if read && s.stopping == nil && (p.Tool == outputTool || p.Tool == locateTool) {
		s.ran(p)
		s.decide(request, verdict{Allow: true})
		return
	}
	auto := s.grants.mode == chat.ModeAuto
	// of a call that in Auto is reviewed if nothing else decides it
	reviewable := auto && read
	covers := reach{covers: chat.CoversOnce}
	secret := ""
	var harm chat.Harm
	var risk chat.Risk
	onlyOnce := false
	if read {
		dir := s.folder(p.Dir)
		if !reads(p.Tool) && !editing(p.Tool) {
			secret = secretArgument(dir, p.Input)
		}
		if command, ok := commandOf(p.Tool, p.Input); ok {
			found := filter.Risks(command, dir, onDisk)
			harm = chat.Harm(found.Harm)
			// in Yolo what cannot be told is not taken as harm
			if s.grants.mode == chat.ModeYolo && harm == chat.HarmUnknown {
				harm = ""
			}
			outside := found.Global || found.Unplaced || s.grants.outside(found.Writes)
			risk, onlyOnce = riskOf(s.grants.mode, found, outside)
			// what a script does is decided as if it was written in the command
			if auto {
				in := s.scriptRisks(dir, found)
				// also when the command itself already goes to the person
				if in.forced {
					s.decide(request, s.block(p.ID, s.opts.Words.Say("pi.blocked.forced"), nil))
					return
				}
				if secret == "" && harm == "" && risk == "" {
					secret, harm, risk = in.secret, in.harm, in.risk
					onlyOnce = secret != "" || harm != "" || risk != ""
				}
			}
		}
		// a command that names keys or destroys something is asked about every time
		if secret == "" && harm == "" && !onlyOnce {
			covers = s.grants.reach(p.Tool, p.Input)
		}
		if covers.covers == chat.CoversFile {
			risk = chat.RiskOutside
		}
		// an edit is only of this time, and one out of the folder or that cannot
		// be told is not left to the review
		if auto && editing(p.Tool) {
			reviewable = covers.covers == chat.CoversProject
			covers = reach{covers: chat.CoversOnce}
		}
	}
	// not during a stop: the question is cancelled and the tool does not run
	if read && s.stopping != nil && reads(p.Tool) {
		s.respond(uiResponse{Type: "extension_ui_response", ID: request, Cancelled: true})
		return
	}
	// with a risk the mode lets nothing run: only a yes already given does
	allows := s.grants.allows
	if risk != "" || auto {
		allows = s.grants.covered
	}
	free := reads(p.Tool) && !(auto && s.readsOutside(p))
	if read && s.stopping == nil && secret == "" && harm == "" && (free || allows(covers)) {
		s.ran(p)
		s.decide(request, verdict{Allow: true})
		return
	}
	message := string(p.Input)
	if command, ok := commandOf(p.Tool, p.Input); ok {
		message = command
	}
	ask := chat.Ask{Kind: chat.AskPermission, Tool: p.ID, Title: p.Tool, Message: message, Covers: covers.covers, File: covers.file, Secret: secret, Harm: harm, Risk: risk}
	if reviewable && s.stopping == nil && secret == "" && harm == "" && risk == "" {
		s.review(request, p, covers, ask)
		return
	}
	s.open(&question{id: request, kind: ask.Kind, reach: covers, call: p}, ask)
}

// riskOf is why a command is asked about in that mode, "" if no risk makes it,
// and whether the yes to it is only for that once.
func riskOf(mode chat.Mode, found filter.Risk, outside bool) (chat.Risk, bool) {
	switch {
	case found.Publishes:
		return chat.RiskPublish, true
	case found.Downloaded:
		return chat.RiskDownloaded, true
	case outside:
		return chat.RiskOutside, false
	case mode == chat.ModeAuto: // the rest is reviewed
		if found.Unclear {
			return chat.RiskUnclear, false
		}
		return "", false
	case mode == chat.ModeYolo:
		return "", false
	case found.Server:
		return chat.RiskServer, false
	case found.Requests:
		return chat.RiskRequest, false
	case found.Rebases:
		return chat.RiskRebase, false
	case found.Pushes:
		return chat.RiskPush, false
	case found.Unclear:
		return chat.RiskUnclear, false
	}
	return "", false
}

// ran keeps what is followed of a call that is let run.
func (s *Session) ran(p permissionRequest) {
	s.count(p)
	s.stuck.start(p)
	if p.Tool == "bash" || editing(p.Tool) {
		if s.underway == nil {
			s.underway = map[string]permissionRequest{}
		}
		s.underway[p.ID] = p
	}
}

// statPath looks at the disk; a test sees what is asked of it.
var statPath = os.Stat

// onDisk tells what there is at a path. What cannot be looked at is taken as a
// file that exists. A path of the network is not looked at: that would connect to
// its host before the person answers.
func onDisk(path string) (found, folder bool) {
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		return true, false
	}
	info, err := statPath(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist), false
	}
	return true, info.IsDir()
}

// folder is the one Pi resolves relative paths against.
func (s *Session) folder(told string) string {
	if told != "" {
		return told
	}
	dir, err := chatDir(s.grants.dir)
	if err != nil {
		return s.grants.dir
	}
	return dir
}

// decide sends the extension a verdict.
func (s *Session) decide(id string, v verdict) {
	s.respond(uiResponse{Type: "extension_ui_response", ID: id, Value: encodeVerdict(v)})
}

// searched answers the output of grep without the files with keys. One that
// cannot be read is cancelled, and the extension shows nothing.
func (s *Session) searched(r uiRequest) {
	var p permissionRequest
	if json.Unmarshal([]byte(r.Placeholder), &p) != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	b, _ := json.Marshal(map[string]string{"text": hideSecrets(s.opts.Words, s.folder(p.Dir), p.Input, p.Output)}) // a string: it cannot fail
	text := string(b)
	s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Value: &text})
}

func encodeVerdict(v verdict) *string {
	b, _ := json.Marshal(v) // a boolean and strings: it cannot fail
	out := string(b)
	return &out
}
