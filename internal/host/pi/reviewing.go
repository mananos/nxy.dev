package pi

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/filter"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// In Auto the model of the chat reviews an action before it runs. The extension
// gets the request as the verdict of the permission, asks the model apart and
// comes back with what it said. Only a whole yes, of an action that is still
// what was reviewed, lets it run: with anything else the person decides.

const (
	reviewTitle = "nxy:revision" // of the input that sends what the model said
	spendStatus = "nxy:gasto"    // of what a review spent that came too late
)

// errScriptChanged is why a script about to change is not reviewed.
var errScriptChanged = words.NewFault("pi.review.script_changed")

// reviewOrder is the request the extension sends to the model.
type reviewOrder struct {
	ID      string `json:"id"`
	System  string `json:"system"`
	Message string `json:"message"`
	Wait    int64  `json:"wait"` // in milliseconds
}

// reviewAnswer is what the extension says of a review.
type reviewAnswer struct {
	ID      string     `json:"id"`
	Late    bool       `json:"late"`   // it did not come in time
	Failed  bool       `json:"failed"` // there was no request
	Message *piMessage `json:"message"`
}

// underReview is an action that waits for its review.
type underReview struct {
	call permissionRequest
	// reach and ask are of the question for the person if there is no yes
	reach   reach
	ask     chat.Ask
	mode    chat.Mode
	news    int // said.news when it was sent
	scripts []seenScript
}

// review sends a call to be reviewed, answering the request of Pi with that id.
// What cannot be sent is asked to the person.
func (s *Session) review(request string, p permissionRequest, covers reach, ask chat.Ask) {
	sent, err := reviewRequest(reviewAsked{
		Heard: s.said.heard, Waiting: s.said.waiting, Tool: p.Tool, Input: p.Input,
		Dir: s.folder(p.Dir), Model: s.modelSaid, About: p.About, Env: s.opts.Env,
	})
	if err == nil {
		err = s.touched(p.ID, sent.Scripts)
	}
	if err != nil {
		s.unreviewed(request, p, covers, ask, chat.Review{Failed: true, Reason: s.opts.Words.Error(err)})
		return
	}
	s.reviewsSent++
	id := "r" + strconv.Itoa(s.reviewsSent)
	if s.reviews == nil {
		s.reviews = map[string]*underReview{}
	}
	s.reviews[id] = &underReview{call: p, reach: covers, ask: ask, mode: s.grants.mode, news: s.said.news, scripts: sent.Scripts}
	s.unpaid = with(s.unpaid, id)
	s.decide(request, verdict{Review: &reviewOrder{ID: id, System: sent.System, Message: sent.Message, Wait: reviewWait.Milliseconds()}})
}

// unreviewed asks the person about a call that has no yes of a review, and says
// why.
func (s *Session) unreviewed(request string, p permissionRequest, covers reach, ask chat.Ask, why chat.Review) {
	ask.Review = &why
	s.open(&question{id: request, kind: ask.Kind, reach: covers, call: p}, ask)
}

// reviewAnswered takes what the model said of an action and decides it.
func (s *Session) reviewAnswered(r uiRequest) {
	var a reviewAnswer
	// one that cannot be read names no review, and lets nothing run
	_ = json.Unmarshal([]byte(r.Placeholder), &a)
	s.paid(a.ID, a.Message)
	u := s.reviews[a.ID]
	delete(s.reviews, a.ID)
	if u == nil || s.stopping != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	if u.mode != s.grants.mode {
		s.decideAgain(r.ID, u.call)
		return
	}
	var got reviewed
	var err error
	switch {
	case a.Late:
		err = reviewLate()
	case a.Failed || a.Message == nil:
		got, err = reviewReply("", "error")
	default:
		got, err = reviewReply(textOf(a.Message.Content), a.Message.StopReason)
	}
	switch {
	case err != nil:
		s.unreviewed(r.ID, u.call, u.reach, u.ask, chat.Review{Failed: true, Reason: s.opts.Words.Error(err)})
		return
	case !got.Allow:
		s.unreviewed(r.ID, u.call, u.reach, u.ask, chat.Review{Reason: got.Reason})
		return
	// with something new from the person the yes is of another conversation
	case u.news != s.said.news:
		s.decideAgain(r.ID, u.call)
		return
	}
	if err = stillSame(u.scripts); err == nil {
		err = s.touched(u.call.ID, u.scripts)
	}
	if err != nil {
		s.unreviewed(r.ID, u.call, u.reach, u.ask, chat.Review{Failed: true, Reason: s.opts.Words.Error(err)})
		return
	}
	v := s.letRun(u.call)
	if v.Allow {
		s.emit(chat.Event{Type: chat.ToolReviewed, ID: u.call.ID})
	}
	s.decide(r.ID, v)
}

// decideAgain goes over a call whose review no longer counts, as things are now.
func (s *Session) decideAgain(request string, p permissionRequest) {
	if reads(p.Tool) || editing(p.Tool) {
		if why := blockedWhy(s.opts.Words, s.folder(p.Dir), p.Tool, p.Input); why != "" {
			s.decide(request, s.block(p.ID, why, nil))
			return
		}
	}
	s.consult(request, p, true)
}

// paid adds what a review spent, only once for each one.
func (s *Session) paid(id string, m *piMessage) {
	if m == nil || !s.unpaid[id] {
		return
	}
	delete(s.unpaid, id)
	spend := &chat.Spend{} // what was not reported leaves the cost partial
	if told := spent(m); len(told) > 0 {
		spend = told[0].Usage
	}
	spend.Review = true
	s.emit(chat.Event{Type: chat.Usage, Usage: spend})
}

// spentLate takes what a review spent that nxy no longer waits for.
func (s *Session) spentLate(status string) {
	var a reviewAnswer
	if json.Unmarshal([]byte(status), &a) == nil {
		s.paid(a.ID, a.Message)
	}
}

// touched fails if an edit or a command that did not end may change one of the
// scripts of another call.
func (s *Session) touched(call string, scripts []seenScript) error {
	if len(scripts) == 0 {
		return nil
	}
	for id, p := range s.underway {
		if id == call {
			continue
		}
		dir := s.folder(p.Dir)
		var writes []string
		if command, ok := commandOf(p.Tool, p.Input); ok {
			found := filter.Risks(command, dir, onDisk)
			if found.Unplaced {
				return errScriptChanged
			}
			writes = found.Writes
		} else if raw, ok := fieldOf(p.Input, "path"); ok {
			path, err := piPath(dir, raw)
			if err != nil {
				return errScriptChanged
			}
			writes = []string{path}
		}
		for _, w := range writes {
			if real, err := realFile(w); err == nil {
				w = real
			}
			if slices.ContainsFunc(scripts, func(script seenScript) bool {
				file := script.file
				if real, err := realFile(file); err == nil {
					file = real
				}
				return pathKey(w) == pathKey(file) || within(w, file)
			}) {
				return errScriptChanged
			}
		}
	}
	return nil
}

// scriptRisk is what the scripts of a command do that the person decides.
type scriptRisk struct {
	forced bool
	secret string
	harm   chat.Harm
	risk   chat.Risk
}

// scriptRisks reads the scripts of a shell, of package.json, of PowerShell and
// of cmd and the recipes that a command runs, and those they run. What cannot be
// seen whole is not reviewed either, but what was read of it counts here.
func (s *Session) scriptRisks(dir string, command filter.Risk) (res scriptRisk) {
	read := &scriptReader{dir: dir}
	_ = read.follow(command) // reviewRequest says why it failed
	for _, script := range read.seen {
		commands, where := shellText(script, dir)
		for _, text := range commands {
			var found filter.Risk
			if slices.Contains(windowsExtensions, strings.ToLower(filepath.Ext(script.file))) {
				found = filter.RisksOfFile(script.file, text, where, onDisk)
			} else {
				found = filter.Risks(text, where, onDisk)
			}
			res.forced = res.forced || found.Forced
			if res.secret == "" {
				res.secret = namedSecret(where, text)
			}
			if res.harm == "" && found.Harm != filter.Unknown {
				res.harm = chat.Harm(found.Harm)
			}
			switch {
			case res.risk != "":
			case found.Publishes:
				res.risk = chat.RiskPublish
			case found.Downloaded:
				res.risk = chat.RiskDownloaded
			case found.Global || found.Unplaced || s.grants.outside(found.Writes):
				res.risk = chat.RiskOutside
			}
		}
	}
	return res
}

// shellText are the commands of a script that can be read, and the folder they
// run in; none of any other.
func shellText(script seenScript, dir string) ([]string, string) {
	base := strings.ToLower(filepath.Base(script.file))
	ext := filepath.Ext(base)
	switch {
	case script.Binary:
	case base == "package.json":
		var run map[string]string
		if json.Unmarshal([]byte(script.Content), &run) != nil {
			return nil, dir
		}
		var commands []string
		for _, command := range run {
			commands = append(commands, command)
		}
		slices.Sort(commands)
		return commands, filepath.Dir(script.file)
	case slices.Contains(makefiles, base) || ext == ".mk" || ext == ".just":
		return script.recipes, filepath.Dir(script.file)
	case slices.Contains(windowsExtensions, ext) || slices.Contains(shellExtensions, ext) || shebang.MatchString(script.Content):
		return []string{script.Content}, dir
	// one without an extension nor a first line that says what runs it
	case ext == "" && !strings.HasPrefix(script.Content, "#!"):
		return []string{script.Content}, dir
	}
	return nil, dir
}

// readsOutside reports whether a tool that only reads goes out of the folder.
func (s *Session) readsOutside(p permissionRequest) bool {
	raw, ok := fieldOf(p.Input, "path")
	if !ok || raw == "" {
		return false
	}
	if strings.HasPrefix(raw, `\\`) || strings.HasPrefix(raw, "//") {
		return true // looking at it would connect to its host
	}
	dir := s.folder(p.Dir)
	path, err := piPath(dir, raw)
	if err != nil {
		return true
	}
	// the folder itself is not outside
	folder, errFolder := realFile(dir)
	file, errFile := realFile(path)
	if errFolder == nil && errFile == nil && pathKey(folder) == pathKey(file) {
		return false
	}
	return s.grants.outside([]string{path})
}
