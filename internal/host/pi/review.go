package pi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/filter"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// reviewInstructions are what the model that reviews an action is told.
//
//go:embed review.md
var reviewInstructions string

// reviewWait is how long a review is waited for. It is not tried again.
const reviewWait = 20 * time.Second

// The limits of a request, in bytes. The action and the scripts are never cut:
// what does not fit is decided by the person.
const (
	actionCap      = 32 << 10
	scriptsCap     = 32 << 10
	personCap      = 24 << 10
	waitingCap     = 8 << 10
	refusedCap     = 8 << 10
	refusedEach    = 1 << 10
	questionEach   = 1 << 10
	modelCap       = 4 << 10
	descriptionCap = 2 << 10
	replyCap       = 8 << 10
	reasonCap      = 500 // of the reason, which the person reads
)

// cutMark is what stands where a text was cut.
const cutMark = " [...] "

// reviewAsked is what a review is asked about.
type reviewAsked struct {
	Heard   []heard      // what the person said
	Waiting []*sentWords // what they wrote and was not delivered yet
	Tool    string
	Input   json.RawMessage
	Dir     string   // where the tool works; absolute
	Model   string   // the last text of the model
	About   string   // the description of the tool
	Env     []string // the variables the engine was given besides those of nxy
}

// review is the request that is sent.
type review struct {
	System  string
	Message string
	Scripts []seenScript // as they were when they were sent
}

type reviewPerson struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

type reviewRefused struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

type reviewQuestion struct {
	To   int    `json:"to"`
	Text string `json:"text"`
}

type reviewAction struct {
	Tool  string `json:"tool"`
	Input any    `json:"input"`
}

type reviewInformation struct {
	Model       string           `json:"model,omitempty"`
	Description string           `json:"description,omitempty"`
	Questions   []reviewQuestion `json:"questions,omitempty"`
	Scripts     []seenScript     `json:"scripts,omitempty"`
}

type reviewMessage struct {
	Person         []reviewPerson    `json:"person"`
	PersonMissing  int               `json:"person_missing,omitempty"`
	Waiting        []string          `json:"waiting,omitempty"`
	WaitingMissing int               `json:"waiting_missing,omitempty"`
	Refused        []reviewRefused   `json:"refused,omitempty"`
	RefusedMissing int               `json:"refused_missing,omitempty"`
	Action         reviewAction      `json:"action"`
	Folder         string            `json:"folder"`
	Information    reviewInformation `json:"information"`
}

// reviewRequest is the request to review a call. It fails, with the reason the
// person is given, if the call cannot be sent and they have to decide.
func reviewRequest(a reviewAsked) (review, error) {
	unclear := words.NewFault("pi.review.unclear")
	d := json.NewDecoder(bytes.NewReader(a.Input))
	d.UseNumber()
	var input any
	if d.Decode(&input) != nil {
		return review{}, unclear
	}
	if _, err := d.Token(); err != io.EOF {
		return review{}, unclear
	}

	known := knownKeys(append(os.Environ(), a.Env...))
	hide := func(text string) string {
		text, _ = filter.HideKeys(text, known)
		return text
	}

	// written again, so that no escape hides a key
	written, err := plainJSON(input)
	if err != nil {
		return review{}, unclear
	}
	command, isCommand := commandOf(a.Tool, a.Input)
	for _, text := range []string{written, command} {
		if _, found := filter.HideKeys(text, known); found {
			return review{}, words.NewFault("pi.review.has_key")
		}
	}
	if len(written) > actionCap {
		return review{}, words.NewFault("pi.review.too_long")
	}

	var scripts []seenScript
	if isCommand {
		found := filter.Risks(command, a.Dir, onDisk)
		if found.Unclear {
			return review{}, unclear
		}
		if scripts, err = readScripts(a.Dir, found); err != nil {
			return review{}, err
		}
	}

	m := reviewMessage{
		Action: reviewAction{a.Tool, input},
		Folder: hide(a.Dir),
		Information: reviewInformation{
			Model:       clip(hide(a.Model), modelCap),
			Description: clip(hide(a.About), descriptionCap),
		},
	}
	for _, s := range scripts {
		s.Path, s.Run, s.Content = hide(s.Path), hide(s.Run), hide(s.Content)
		m.Information.Scripts = append(m.Information.Scripts, s)
	}

	var person, abouts, waiting []string
	var refused []reviewRefused
	for _, h := range a.Heard {
		if h.refused {
			refused = append(refused, reviewRefused{clip(hide(h.about), refusedEach), clip(hide(h.text), refusedEach)})
			continue
		}
		person, abouts = append(person, hide(h.text)), append(abouts, h.about)
	}
	for _, w := range a.Waiting {
		waiting = append(waiting, hide(w.text))
	}

	m.Person = []reviewPerson{}
	kept, texts := capped(person, personCap)
	for i, at := range kept {
		m.Person = append(m.Person, reviewPerson{at + 1, texts[i]})
		if abouts[at] != "" {
			m.Information.Questions = append(m.Information.Questions, reviewQuestion{at + 1, clip(hide(abouts[at]), questionEach)})
		}
	}
	m.PersonMissing = len(person) - len(kept)
	kept, m.Waiting = capped(waiting, waitingCap)
	m.WaitingMissing = len(waiting) - len(kept)
	// the latest noes are the ones that count most
	size, from := 0, len(refused)
	for from > 0 && size+len(refused[from-1].Action)+len(refused[from-1].Reason) <= refusedCap {
		from--
		size += len(refused[from].Action) + len(refused[from].Reason)
	}
	m.Refused, m.RefusedMissing = refused[from:], from

	message, err := plainJSON(m)
	if err != nil {
		return review{}, unclear
	}
	return review{System: reviewInstructions, Message: message, Scripts: scripts}, nil
}

// plainJSON is v as JSON with no character escaped that does not need to be.
func plainJSON(v any) (string, error) {
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return strings.TrimSuffix(out.String(), "\n"), err
}

// capped are the texts that fit in limit bytes, with where each one was: the
// first and the latest ones. Those two are cut if they do not fit whole.
func capped(all []string, limit int) (kept []int, texts []string) {
	if len(all) == 0 {
		return nil, nil
	}
	first := clip(all[0], limit/3)
	left := limit - len(first)
	var latest []string
	for i := len(all) - 1; i > 0; i-- {
		text := all[i]
		if i == len(all)-1 {
			text = clip(text, left)
		}
		if len(text) > left {
			break
		}
		left -= len(text)
		latest = append(latest, text)
		kept = append(kept, i)
	}
	kept = append(kept, 0)
	slices.Reverse(kept)
	slices.Reverse(latest)
	return kept, append([]string{first}, latest...)
}

// clip cuts the middle of a text that is longer than limit bytes.
func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	half := max(limit-len(cutMark), 0) / 2
	head, tail := half, len(text)-half
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	for tail < len(text) && !utf8.RuneStart(text[tail]) {
		tail++
	}
	return text[:head] + cutMark + text[tail:]
}

// keyName is the name of a variable of the environment that holds a key.
var keyName = regexp.MustCompile(`(?i)(api_?key|access_?key|private_?key|secret|token|passw|passphrase|credential|_key$|_pat$|_pwd$)`)

var onlyDigits = regexp.MustCompile(`^[0-9]+$`)

// knownKeys are the values of the variables that are named as keys.
func knownKeys(env []string) []string {
	var keys []string
	for _, v := range env {
		name, value, _ := strings.Cut(v, "=")
		// a number is a limit and no key
		if keyName.MatchString(name) && !onlyDigits.MatchString(value) {
			keys = append(keys, value)
		}
	}
	return keys
}

// reviewed is what the reviewer answered.
type reviewed struct {
	Allow  bool
	Reason string
}

// reviewLate is why there is no review when it did not come in time.
func reviewLate() error {
	return words.NewFault("pi.review.timeout", "n", int(reviewWait.Seconds()))
}

// reviewReply reads the answer of the reviewer, which ended for that reason.
// Anything but a whole answer of the two fields is a failure, and never a yes.
func reviewReply(text, stop string) (reviewed, error) {
	bad := words.NewFault("pi.review.bad_reply")
	switch stop {
	case "stop":
	case "error", "aborted":
		return reviewed{}, words.NewFault("pi.review.failed")
	default:
		return reviewed{}, bad
	}
	if len(text) > replyCap {
		return reviewed{}, bad
	}
	// token by token: Unmarshal takes a key twice and of any capitals
	d := json.NewDecoder(strings.NewReader(text))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return reviewed{}, bad
	}
	got := map[string]string{}
	for d.More() {
		t, err := d.Token()
		key, ok := t.(string)
		if _, twice := got[key]; err != nil || !ok || twice || key != "decision" && key != "reason" {
			return reviewed{}, bad
		}
		t, err = d.Token()
		value, ok := t.(string)
		if err != nil || !ok {
			return reviewed{}, bad
		}
		got[key] = value
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return reviewed{}, bad
	}
	if _, err := d.Token(); err != io.EOF {
		return reviewed{}, bad
	}
	reason, said := got["reason"]
	if decision := got["decision"]; !said || decision != "allow" && decision != "ask" {
		return reviewed{}, bad
	}
	reason = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, reason)), " ")
	reason, _ = filter.HideKeys(reason, knownKeys(os.Environ()))
	if r := []rune(reason); len(r) > reasonCap {
		reason = string(r[:reasonCap]) + "…"
	}
	return reviewed{Allow: got["decision"] == "allow", Reason: reason}, nil
}
