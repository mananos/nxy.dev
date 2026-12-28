package render

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// AskView is how far the person got with the answer to an open question.
type AskView struct {
	ID       string // of the question
	Selected int    // option marked, from 1; 0 for none
	Writing  bool   // the option marked is answered writing, and it is being done
	Number   int    // place of the question among the open ones, from 1
	Total    int    // open questions
	Text     string // what is being written as the answer or the reason
	Cursor   int    // byte of Text the cursor is before
}

// Role is what choosing an option of a question does.
type Role int

const (
	RoleValue  Role = iota // of a list: it is answered with its text
	RoleYes                // only this time
	RoleAlways             // for the whole chat
	RoleNo
	RoleWhy // a no, writing first what is preferred
	RoleOwn // writing an answer that is not in the list
	// of a step that repeats
	RoleTry   // writing what to try
	RoleGo    // letting it go on
	RoleLeave // stopping there
)

// Choice is one option of a question.
type Choice struct {
	Text  string
	Role  Role
	About string // what is said of it, if anything
}

// Choices are what a question can be answered with by choosing: none for one
// that is answered writing.
func Choices(w *words.Words, q chat.Ask) []Choice {
	switch q.Kind {
	case chat.AskSelect:
		var out []Choice
		for i, o := range q.Options {
			c := Choice{Text: o, Role: RoleValue}
			if i < len(q.About) {
				c.About = q.About[i]
			}
			out = append(out, c)
		}
		return append(out, Choice{Text: w.Say("shell.ask.own"), Role: RoleOwn})
	case chat.AskConfirm:
		return []Choice{{Text: w.Say("shell.ask.agree"), Role: RoleYes}, {Text: w.Say("shell.ask.deny"), Role: RoleNo}}
	case chat.AskPermission:
		var out []Choice
		once := Choice{Text: w.Say("shell.ask.this_time"), Role: RoleYes}
		no := []Choice{{Text: w.Say("shell.ask.deny"), Role: RoleNo}, {Text: w.Say("shell.ask.deny_why"), Role: RoleWhy}}
		if q.Search != nil { // the yes is for the web, not for the chat
			out = []Choice{once, {Text: w.Say("shell.ask.deny"), Role: RoleNo}}
			if q.Covers != chat.CoversOnce {
				out = slices.Insert(out, 0, Choice{Text: w.Say("shell.web.ask.yes"), Role: RoleAlways})
			}
			return out
		}
		if q.Harm != "" || onceOnly(q.Risk) { // the nos first, and never for the chat
			return append(no, once)
		}
		switch {
		case q.Covers != chat.CoversOnce:
			out = []Choice{once, {Text: forTheChat(w, q), Role: RoleAlways}}
		// or the one of the browser, or one left by a review
		case q.Secret != "", q.Site != "", q.Review != nil:
			out = []Choice{once}
		default: // the yes says why there is none for the chat
			out = []Choice{{Text: forTheChat(w, q), Role: RoleYes}}
		}
		return append(out, no...)
	case chat.AskStuck:
		return []Choice{
			{Text: w.Say("shell.stuck.try"), Role: RoleTry},
			{Text: w.Say("shell.stuck.go_on"), Role: RoleGo},
			{Text: w.Say("shell.stuck.leave"), Role: RoleLeave},
		}
	}
	return nil
}

// StuckWords says what a step that repeats did.
func StuckWords(w *words.Words, q chat.Ask) string {
	command := q.Title == "bash"
	switch {
	case command && q.Failed:
		return w.Say("shell.stuck.ran_failed", "times", q.Times)
	case command:
		return w.Say("shell.stuck.ran_same", "times", q.Times)
	case q.Failed:
		return w.Say("shell.stuck.did_failed", "times", q.Times)
	}
	return w.Say("shell.stuck.did_same", "times", q.Times)
}

// stuckLines say what repeated and, under it, the step.
func stuckLines(w *words.Words, q chat.Ask, indent string) []line {
	step := lines(visible(wanted(q)))
	if q.Title != "bash" { // a command says by itself what it is
		step = append([]string{oneLine(q.Title)}, step...)
	}
	out := []line{text(StuckWords(w, q), harmful)}
	for _, l := range step {
		out = append(out, line{spans: []span{{indent + l, bold}}, hang: len(indent)})
	}
	return out
}

// SearchWhere names the searchers a search goes to and where they are, empty if
// it is not known.
func SearchWhere(s chat.Search) string {
	if s.Searcher == "" || s.Site == "" {
		return s.Searcher
	}
	return s.Searcher + " (" + s.Site + ")"
}

// searchGoes says where a search goes, with what of the person, what the
// searcher may do with it, and whether it may go to another.
func searchGoes(w *words.Words, s chat.Search) string {
	if s.Searcher == "" {
		return w.Say("shell.web.ask.unknown")
	}
	with := w.Say("shell.web.ask.with.none")
	switch {
	case s.Account && s.Key:
		with = w.Say("shell.web.ask.with.both")
	case s.Account:
		with = w.Say("shell.web.ask.with.account")
	case s.Key:
		with = w.Say("shell.web.ask.with.key")
	}
	where := SearchWhere(s)
	var said string
	switch {
	case strings.Contains(s.Searcher, ", "):
		said = w.Say("shell.web.ask.goes_all", "where", where, "with", with)
		if s.Reuses {
			said += " " + w.Say("shell.web.ask.reuses")
		}
	case s.Reuses:
		said = w.Say("shell.web.ask.goes_reuses", "where", where, "with", with)
	default:
		said = w.Say("shell.web.ask.goes", "where", where, "with", with)
	}
	if s.Fixed {
		return said + " " + w.Say("shell.web.ask.fixed")
	}
	return said + " " + w.Say("shell.web.ask.other")
}

// searchLines say what is searched and, apart, where it goes.
func searchLines(w *words.Words, q chat.Ask, indent string, head style) []line {
	out := []line{text(w.Say("shell.web.ask.title"), head)}
	for _, l := range lines(visible(cmp.Or(q.Search.Query, q.Message))) {
		out = append(out, line{spans: []span{{indent + l, bold}}, hang: len(indent)})
	}
	said := line{spans: []span{{indent + searchGoes(w, *q.Search), dim}}, hang: len(indent)}
	return append(out, text("", plain), said)
}

// readLines say which page is read and, apart, why it asks. What else the call
// says is shown too.
func readLines(w *words.Words, q chat.Ask, indent string, head style) []line {
	out := []line{text(w.Say("shell.web.ask.read"), head)}
	for _, l := range lines(visible(wanted(q))) {
		how := plain
		if name, address, ok := strings.Cut(l, ": "); ok && name == "url" {
			l, how = address, bold
		}
		out = append(out, line{spans: []span{{indent + l, how}}, hang: len(indent)})
	}
	why := w.Say("shell.web.ask.read.unseen")
	switch {
	case q.Covers == chat.CoversOnce:
		why = w.Say("shell.web.ask.read.session")
	case q.Review != nil: // the review says why it asks
		return out
	}
	return append(out, text("", plain), line{spans: []span{{indent + why, dim}}, hang: len(indent)})
}

// Marked is the option a question comes with, from 1: the no of what is
// delicate, a yes or no, a file with keys and a command that harms, publishes
// or runs what was downloaded, and else the first. 0 for a question that is
// answered writing.
func Marked(w *words.Words, q chat.Ask) int {
	choices := Choices(w, q)
	if q.Kind == chat.AskConfirm || q.Kind == chat.AskPermission && (q.Secret != "" || q.Harm != "" || onceOnly(q.Risk)) {
		return 1 + slices.IndexFunc(choices, func(c Choice) bool { return c.Role == RoleNo })
	}
	return min(len(choices), 1)
}

// harmKeys name what is said of each kind of harm.
var harmKeys = map[chat.Harm]string{
	chat.HarmDelete:    "shell.harm.delete",
	chat.HarmOverwrite: "shell.harm.overwrite",
	chat.HarmDiscard:   "shell.harm.discard",
	chat.HarmUnknown:   "shell.harm.unknown",
}

// HarmWords says what a command destroys.
func HarmWords(w *words.Words, h chat.Harm) string { return w.Say(harmKeys[h]) }

// onceOnly reports whether a risk is only allowed once, as what harms is.
func onceOnly(r chat.Risk) bool { return r == chat.RiskPublish || r == chat.RiskDownloaded }

// riskKeys name what is said of each kind of risk.
var riskKeys = map[chat.Risk]string{
	chat.RiskPublish:    "shell.risk.publish",
	chat.RiskDownloaded: "shell.risk.downloaded",
	chat.RiskOutside:    "shell.risk.outside",
	chat.RiskServer:     "shell.risk.server",
	chat.RiskPush:       "shell.risk.push",
	chat.RiskRebase:     "shell.risk.rebase",
	chat.RiskRequest:    "shell.risk.pr",
	chat.RiskUnclear:    "shell.risk.unclear",
}

// RiskWords says why a permission is asked about, of one that has a risk.
func RiskWords(w *words.Words, q chat.Ask) string {
	if q.Risk == chat.RiskOutside && q.File != "" {
		return w.Say("shell.risk.outside_file", "file", shownFile(q.File))
	}
	return w.Say(riskKeys[q.Risk])
}

// riskLine is RiskWords as it is drawn.
func riskLine(w *words.Words, q chat.Ask) line {
	how := attention
	if onceOnly(q.Risk) {
		how = harmful
	}
	return text(RiskWords(w, q), how)
}

// reviewReasonMost is the most runes shown of the reason of a review.
const reviewReasonMost = 200

// ReviewReason is the reason of a review as a sentence: a model wrote it, so it
// goes on one line, without orders to the terminal and not too long.
func ReviewReason(w *words.Words, r chat.Review) string {
	said := oneLine(r.Reason)
	if said == "" {
		said = w.Say("shell.review.no_reason")
	}
	if runes := []rune(said); len(runes) > reviewReasonMost {
		return string(runes[:reviewReasonMost]) + "…"
	}
	if strings.HasSuffix(said, "…") || strings.HasSuffix(said, "?") || strings.HasSuffix(said, "!") {
		return said
	}
	return strings.TrimRight(said, ".") + "."
}

// ReviewWords says why a review leaves a permission to the person.
func ReviewWords(w *words.Words, r chat.Review) string {
	if r.Failed {
		return w.Say("shell.review.failed", "reason", ReviewReason(w, r))
	}
	return w.Say("shell.review.said", "reason", ReviewReason(w, r))
}

// reviewLine is ReviewWords as it is drawn.
func reviewLine(w *words.Words, r chat.Review) line { return text(ReviewWords(w, r), attention) }

// shownFile is a path as it is said inside a text.
func shownFile(path string) string {
	file := visible(path)
	if strings.ContainsAny(file, "\n\t") { // it would draw rows that look like options
		file = strconv.Quote(path)
	}
	return file
}

// forTheChat is the yes for the whole chat, saying what it allows without
// asking again.
func forTheChat(w *words.Words, q chat.Ask) string {
	switch q.Covers {
	case chat.CoversProject:
		return w.Say("shell.ask.chat.project")
	case chat.CoversFile:
		return w.Say("shell.ask.chat.file", "file", shownFile(q.File))
	case chat.CoversCommand:
		return w.Say("shell.ask.chat.command")
	case chat.CoversCall:
		return w.Say("shell.ask.chat.call")
	case chat.CoversSite:
		return w.Say("shell.ask.chat.site", "site", oneLine(visible(q.Site)))
	}
	return w.Say("shell.ask.chat.once")
}

// asked is the open question of the view.
func asked(v View) *chat.Ask {
	if i := askedAt(v); i >= 0 {
		return v.Chat.Items[i].Question
	}
	return nil
}

// askedAt is the item of the open question of the view, or -1.
func askedAt(v View) int {
	if v.Ask == nil {
		return -1
	}
	is := func(it chat.Item) bool { return it.Kind == chat.KindQuestion && it.Open && it.ID == v.Ask.ID }
	if !v.known {
		return slices.IndexFunc(v.Chat.Items, is)
	}
	for _, i := range v.open {
		if is(v.Chat.Items[i]) {
			return i
		}
	}
	return -1
}

// writing reports whether something is being written as the answer.
func writing(v View) bool {
	q := asked(v)
	return q != nil && (q.Kind == chat.AskInput || q.Kind == chat.AskEditor || v.Ask.Writing)
}

// roleOf is what the marked option of the view does, RoleValue if none is.
func roleOf(v View) Role {
	choices := Choices(v.Words, *asked(v))
	if n := v.Ask.Selected; n > 0 && n <= len(choices) {
		return choices[n-1].Role
	}
	return RoleValue
}

// counted says which of the open questions is the current one, if there are more.
func counted(v View) string {
	if v.Ask.Total < 2 {
		return ""
	}
	return v.Words.Say("shell.ask.count", "number", v.Ask.Number, "total", v.Ask.Total)
}

// writingOwn reports whether what is being written is in the place of an option:
// an answer that is not in the list, or what to try.
func writingOwn(v View) bool {
	q := asked(v)
	return q != nil && v.Ask.Writing &&
		(q.Kind == chat.AskSelect && roleOf(v) == RoleOwn || q.Kind == chat.AskStuck && roleOf(v) == RoleTry)
}

// askKeys are the keys of the open question, as keyRow takes them.
func askKeys(v View) string {
	out := optionKeys(v.Words)
	switch q := asked(v); {
	case q.Kind == chat.AskInput || q.Kind == chat.AskEditor:
		out = v.Words.Say("shell.ask.keys_write")
	case v.Ask.Writing && roleOf(v) == RoleWhy:
		out = v.Words.Say("shell.ask.keys_why")
	case v.Ask.Writing:
		out = v.Words.Say("shell.ask.keys_own")
	}
	if v.Ask.Total > 1 {
		out += " · " + v.Words.Say("shell.ask.keys.next")
	}
	// the question of a step that repeats has an option that stops
	if writingOwn(v) || asked(v).Kind == chat.AskStuck {
		return out
	}
	return out + " · " + v.Words.Say("shell.ask.keys.stop")
}

// writeHint is what is said where an answer chosen to be written is still empty.
func writeHint(v View) string {
	switch {
	case !v.Ask.Writing || v.Ask.Text != "":
		return ""
	case roleOf(v) == RoleWhy:
		return v.Words.Say("shell.ask.why")
	case roleOf(v) == RoleTry:
		return v.Words.Say("shell.stuck.try_hint")
	}
	return v.Words.Say("shell.ask.own_hint")
}

// askParts say how to answer the open question, under what it asks: what is to
// be known before choosing, the options with what is said of each, and for one
// answered writing how to.
func askParts(v View) (warning []line, options, about []string, how *line) {
	q := asked(v)
	if q == nil {
		return nil, nil, nil, nil
	}
	told := func(key string) ([]line, []string, []string, *line) {
		l := text(v.Words.Say(key), attention)
		return nil, nil, nil, &l
	}
	switch q.Kind {
	case chat.AskInput:
		return told("shell.ask.input")
	case chat.AskEditor:
		return told("shell.ask.editor")
	}
	if q.Kind == chat.AskPermission && q.Secret != "" {
		file := oneLine(visible(q.Secret))
		said := v.Words.Say("shell.ask.secret.tool", "file", file)
		if q.Title == "bash" {
			said = v.Words.Say("shell.ask.secret.command", "file", file)
		}
		warning = []line{{spans: []span{{said, attention}}, hang: 2}}
	}
	for _, c := range Choices(v.Words, *q) {
		said := c.Text
		if c.Role == RoleValue { // what an extension offers is one row of text
			said = oneLine(said)
		}
		options, about = append(options, said), append(about, oneLine(c.About))
	}
	return warning, options, about, nil
}

// wanted is what a permission shows: the whole command, or the whole input of
// the tool with its texts as they are.
func wanted(q chat.Ask) string {
	if q.Title == "bash" {
		return q.Message
	}
	d := json.NewDecoder(strings.NewReader(q.Message))
	d.UseNumber() // a float would not show the number that runs
	var in map[string]any
	if d.Decode(&in) != nil || d.More() {
		return q.Message
	}
	var out bytes.Buffer
	fields(&out, "", in)
	return out.String()
}

// fields writes an object one field by line, the path first.
func fields(out *bytes.Buffer, indent string, in map[string]any) {
	keys := slices.Sorted(maps.Keys(in))
	slices.SortStableFunc(keys, func(a, b string) int {
		rank := func(k string) int {
			if k == "path" || k == "file_path" {
				return 0
			}
			return 1
		}
		return rank(a) - rank(b)
	})
	for _, k := range keys {
		value(out, indent, k, in[k])
	}
}

func value(out *bytes.Buffer, indent, name string, v any) {
	out.WriteString(indent + name + ":")
	inner := indent + "  "
	switch v := v.(type) {
	case string:
		if !strings.ContainsAny(v, "\r\n") {
			out.WriteString(" " + v + "\n")
			return
		}
		out.WriteString("\n")
		for _, l := range strings.Split(strings.TrimSuffix(visible(v), "\n"), "\n") {
			out.WriteString(inner + l + "\n")
		}
	case map[string]any:
		out.WriteString("\n")
		fields(out, inner, v)
	case []any:
		out.WriteString("\n")
		for i, e := range v {
			value(out, inner, fmt.Sprintf("%d", i+1), e)
		}
	default:
		b, _ := json.Marshal(v) // a number, a boolean or null: it cannot fail
		out.WriteString(" " + string(b) + "\n")
	}
}

// questionLines shows the whole of what is asked: nothing is allowed unseen.
func questionLines(w *words.Words, it chat.Item) []line {
	q := it.Question
	if q == nil {
		return nil
	}
	if q.Kind == chat.AskStuck {
		return answerLine(w, it, stuckLines(w, *q, "  "))
	}
	if q.Kind == chat.AskPermission && q.Search != nil {
		return answerLine(w, it, searchLines(w, *q, "  ", attention))
	}
	if q.Kind == chat.AskPermission && q.Site != "" {
		return answerLine(w, it, readLines(w, *q, "  ", attention))
	}
	title := oneLine(q.Title)
	message := q.Message
	if q.Kind == chat.AskPermission {
		title = w.Say("shell.permission.title", "title", title)
	}
	out := []line{text(title, attention)}
	if q.Kind == chat.AskPermission {
		message = visible(wanted(*q))
	}
	for _, l := range lines(message) {
		out = append(out, line{spans: []span{{"  " + l, plain}}, hang: 2})
	}
	for n, o := range q.Options {
		out = append(out, line{spans: []span{{fmt.Sprintf("  %d. %s", n+1, oneLine(o)), plain}}, hang: 5})
	}
	if q.Placeholder != "" && it.Open {
		out = append(out, text("  "+oneLine(q.Placeholder), dim))
	}
	return answerLine(w, it, out)
}

// answerLine adds to what was asked how it was answered, if it was.
func answerLine(w *words.Words, it chat.Item, out []line) []line {
	if answer := answered(w, it); answer != "" {
		out = append(out, line{spans: []span{{"  → " + answer, dim}}, hang: 4})
	}
	return out
}

func answered(w *words.Words, it chat.Item) string {
	a := it.Answer
	switch {
	case it.Cancelled || a != nil && a.Cancelled:
		return w.Say("shell.answer.cancelled")
	case a == nil:
		return ""
	case a.Confirmed == nil:
		return oneLine(a.Value)
	case *a.Confirmed && it.Question != nil && it.Question.Kind == chat.AskStuck:
		return w.Say("shell.stuck.went_on")
	case *a.Confirmed && a.Always && it.Question != nil && it.Question.Search != nil:
		return w.Say("shell.answer.always_search")
	case *a.Confirmed && a.Always:
		return w.Say("shell.answer.always")
	case *a.Confirmed:
		return w.Say("shell.ask.yes")
	case a.Value != "":
		return w.Say("shell.answer.no_why", "reason", oneLine(a.Value))
	}
	return w.Say("shell.ask.no")
}
