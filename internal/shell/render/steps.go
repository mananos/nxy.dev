package render

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// verbs name what a tool does: once done, and while it goes on.
var verbs = map[chat.Action]struct{ past, present string }{
	chat.ActionRead:   {"shell.step.read", "shell.step.reading"},
	chat.ActionSearch: {"shell.step.searched", "shell.step.searching"},
	chat.ActionRun:    {"shell.step.ran", "shell.step.running"},
	chat.ActionEdit:   {"shell.step.edited", "shell.step.editing"},
	chat.ActionNote:   {"shell.step.noted", "shell.step.noting"},
	chat.ActionLocate: {"shell.step.located", "shell.step.locating"},
	// a search of the web is not here: its verb is longer than the others and
	// would move where all of them start
	chat.ActionWebRead: {"shell.step.web_read", "shell.step.web_reading"},
}

// column is where what a verb is about starts: the same for every one of them.
func column(w *words.Words) int {
	col := 0
	for action, v := range verbs {
		// while it goes on, a search of places is told with a longer verb than the
		// others: it does not move where all of them start
		if action == chat.ActionLocate {
			col = max(col, Width(w.Say(v.past)))
			continue
		}
		col = max(col, Width(w.Say(v.past)), Width(w.Say(v.present)))
	}
	return col + 2
}

// step is a tool and what was answered to the permission asked for it.
type step struct {
	chat.Item
	permission *chat.Item // nil if none was asked
	answer     chat.Answer
	cancelled  bool
	denied     bool
	waiting    bool      // for the answer to a question
	held       bool      // it repeated, and was not let run
	letRun     time.Time // when it was let go on though it repeated
}

func stepOf(c chat.Chat, i int) step {
	s := step{Item: c.Items[i]}
	s.cancelled = s.Cancelled
	if k := permissionOf(c, i); k >= 0 {
		s.permission = &c.Items[k]
		if a := s.permission.Answer; a != nil {
			s.answer = *a
		}
		s.cancelled = s.cancelled || s.permission.Cancelled || s.answer.Cancelled
		s.waiting = s.permission.Open
	}
	if k := stuckOf(c, i); k >= 0 {
		q := c.Items[k]
		yes := q.Answer != nil && q.Answer.Confirmed != nil && *q.Answer.Confirmed
		s.waiting = s.waiting || q.Open
		s.held, s.letRun = !q.Open && !yes, q.Ended
	}
	s.denied = !s.answer.Cancelled && s.answer.Confirmed != nil && !*s.answer.Confirmed
	return s
}

// ran reports whether it was let run and was not cut.
func (s step) ran() bool { return !s.denied && !s.held && !s.cancelled && !s.Blocked }

func (s step) running() bool { return s.Open && !s.waiting && s.ran() }

// joins reports whether it can be told together with others of its kind: it is
// known, it ended well and has nothing of its own to show. Those of the web are
// told each one by itself.
func (s step) joins() bool {
	return s.Action != "" && !s.ofWeb() && !s.Open && !s.waiting && !s.Failed && s.ran() && !s.card() &&
		(s.Action != chat.ActionRun || len(lines(s.Text)) == 0) && !s.found()
}

// found reports whether it is a search with something to show.
func (s step) found() bool {
	return len(placesOf(s.Item)) > 0 || s.Action == chat.ActionSearch && (s.Count == nil || *s.Count != 0) && len(lines(s.Text)) > 0
}

// card reports whether it is an edit that is shown with the lines it changed.
func (s step) card() bool {
	return s.Action == chat.ActionEdit && len(s.Changes) > 0 && !s.Open && !s.Failed && s.ran()
}

// began is when it started to run: not while the permission or the review was
// waited for.
func (s step) began() time.Time {
	from := s.Began
	if s.letRun.After(from) {
		from = s.letRun
	}
	if s.ReviewedAt.After(from) {
		from = s.ReviewedAt
	}
	if s.permission != nil && s.permission.Ended.After(from) {
		return s.permission.Ended
	}
	return from
}

// took is how long it ran, if it is known.
func (s step) took() (time.Duration, bool) {
	from := s.began()
	if from.IsZero() || s.Ended.IsZero() {
		return 0, false
	}
	return s.Ended.Sub(from), true
}

// elapsed says a time: with tenths the short ones that are over.
func elapsed(w *words.Words, d time.Duration, running bool) string {
	d = max(d, 0)
	switch {
	case d >= time.Minute:
		return w.Say("shell.time.minutes", "minutes", int(d/time.Minute), "seconds", int(d%time.Minute/time.Second))
	case running || d >= 10*time.Second:
		return w.Say("shell.time.seconds", "seconds", int(d/time.Second))
	}
	tenths := int(d.Round(100*time.Millisecond) / (100 * time.Millisecond))
	return w.Say("shell.time.tenths", "whole", tenths/10, "tenth", tenths%10)
}

// silent reports whether item i draws nothing, so it does not part two steps.
func silent(c chat.Chat, i int) bool {
	switch it := c.Items[i]; it.Kind {
	case chat.KindText:
		return strings.Trim(Clean(it.Text), "\n") == ""
	case chat.KindThinking:
		return blankThought(it)
	case chat.KindQuestion:
		return it.Question != nil && it.Question.Kind == chat.AskPermission && toolOf(c, i) >= 0
	}
	return false
}

// joined is the step next to i, going by dir, that is told together with it. It
// is never one of another turn, nor of those before from.
func joined(c chat.Chat, i, dir, from int) (int, bool) {
	a := stepOf(c, i)
	if !a.joins() {
		return 0, false
	}
	for k := i + dir; k >= from && k < len(c.Items); k += dir {
		if (k < c.Turn.Start) != (i < c.Turn.Start) {
			break
		}
		if silent(c, k) {
			continue
		}
		if c.Items[k].Kind != chat.KindTool {
			break
		}
		b := stepOf(c, k)
		return k, b.joins() && b.Action == a.Action && b.Reviewed == a.Reviewed
	}
	return 0, false
}

// what is what a tool was asked to do, or its name if nothing is told.
func (s step) what() string {
	var noted struct{ Text string }
	if s.Action == chat.ActionNote && json.Unmarshal(s.Input, &noted) == nil && noted.Text != "" {
		return summed(noted.Text)
	}
	if out := summary(s.Input); out != "" {
		return out
	}
	return oneLine(s.Tool)
}

// about are the spans of what a step is about: what was searched for goes
// quoted, apart from where.
func (s step) about(w *words.Words) []span {
	if s.ofWeb() {
		return s.webAbout(w)
	}
	// what is looked for in the code is told as it was asked
	var asked struct{ Query string }
	if s.Action == chat.ActionLocate && json.Unmarshal(s.Input, &asked) == nil && asked.Query != "" {
		return []span{{summed(asked.Query), plain}}
	}
	// the memory is searched by words, and a file tree by a pattern
	var in struct{ Pattern, Query, Path string }
	if s.Action != chat.ActionSearch || json.Unmarshal(s.Input, &in) != nil || in.Pattern == "" && in.Query == "" {
		return []span{{s.what(), plain}}
	}
	sought := in.Query
	if in.Pattern != "" {
		sought = unescaped(in.Pattern)
	}
	out := []span{{`"` + summed(sought) + `"`, good}}
	if where := oneLine(visible(in.Path)); where != "" && where != "." {
		out = append(out, span{" " + w.Say("shell.step.in", "path", where), plain})
	}
	return out
}

// unescaped is a pattern without the marks that only make a sign be itself.
func unescaped(pattern string) string {
	return escaped.ReplaceAllString(pattern, "$1")
}

var escaped = regexp.MustCompile(`\\([][(){}.*+?^$|\\])`)

// results are how much it read, found or changed, and how long it took, of what
// is known.
func (s step) results(w *words.Words) []string {
	if s.Open || !s.ran() {
		return nil
	}
	var out []string
	switch o := unread(s.Item); {
	case o != nil: // also of one that failed
		out = append(out, w.Say("shell.step.trimmed", "n", o.Total, "read", o.Read))
	case s.Failed:
	case s.Action == chat.ActionLocate && s.Count != nil:
		out = append(out, w.Say("shell.step.places", "n", *s.Count))
	case s.Action == chat.ActionRead && s.Count != nil:
		out = append(out, w.Say("shell.step.lines", "n", *s.Count))
	case s.Action == chat.ActionSearch && s.Count != nil:
		out = append(out, w.Say("shell.step.results", "n", *s.Count))
	case s.Lines != nil:
		out = append(out, w.Say("shell.step.changed", "added", s.Lines.Added, "removed", s.Lines.Removed))
	}
	if s.ofWeb() {
		out = s.webResults(w)
	}
	if s.Reviewed {
		out = slices.Insert(out, 0, w.Say("shell.step.reviewed"))
	}
	if d, ok := s.took(); ok {
		out = append(out, elapsed(w, d, false))
	}
	return out
}

func right(parts []string) []span {
	if len(parts) == 0 {
		return nil
	}
	return []span{{strings.Join(parts, "   "), dim}}
}

// stepLines draws the tool at i. The first of those that are joined draws them
// all, and the others nothing.
func stepLines(s scene, i int) []line {
	if _, ok := joined(s.chat, i, -1, s.from); ok {
		return nil
	}
	group := []step{stepOf(s.chat, i)}
	for k, ok := joined(s.chat, i, 1, s.from); ok; k, ok = joined(s.chat, k, 1, s.from) {
		group = append(group, stepOf(s.chat, k))
	}
	if len(group) == 1 {
		return oneStep(s, i, group[0])
	}
	w, first := s.words, group[0]
	col := column(w)
	verb := w.Say(verbs[first.Action].past)
	lead := verb + strings.Repeat(" ", col-Width(verb))
	if first.Action == chat.ActionRead { // in one row, with the time of all
		var names []string
		var total time.Duration
		known := true
		for _, g := range group {
			names = append(names, g.what())
			d, ok := g.took()
			total, known = total+d, known && ok
		}
		row := line{spans: []span{{lead, dim}, {strings.Join(names, "  "), plain}}, hang: col}
		var told []string
		if first.Reviewed {
			told = append(told, w.Say("shell.step.reviewed"))
		}
		if known {
			told = append(told, elapsed(w, total, false))
		}
		row.right = right(told)
		return []line{row}
	}
	var out []line
	for _, g := range group {
		out = append(out, line{spans: append([]span{{lead, dim}}, g.about(w)...), hang: col, right: right(g.results(w))})
		lead = strings.Repeat(" ", col)
	}
	return out
}

// oneStep draws the tool at i by itself: lit while it runs.
func oneStep(s scene, i int, t step) []line {
	w, open := s.words, s.open.unfolded(i)
	if t.card() {
		return cardLines(w, t, i >= s.live, open, s.closing)
	}
	if t.ofWeb() {
		return append([]line{stepRow(s, t)}, webOutput(s, t, open)...)
	}
	if places := placesOf(t.Item); len(places) > 0 {
		return append([]line{stepRow(s, t)}, placeLines(s, places, open)...)
	}
	printed, first := stepPrinted(t)
	return append([]line{stepRow(s, t)}, stepOutput(s, t, open, printed, first)...)
}

// stepHead is the verb of a step, or the name of its tool, and what it is about.
func stepHead(w *words.Words, t step) (head string, said []span) {
	verb, ok := verbs[t.Action]
	if t.Action == chat.ActionWebSearch {
		key := "shell.step.web_searched"
		if t.Open && t.ran() {
			key = "shell.step.web_searching"
		}
		return w.Say(key) + "  ", t.about(w)
	}
	if !ok {
		head = oneLine(t.Tool)
		what := summary(t.Input)
		if what != "" {
			head += "  "
		}
		return head, []span{{what, plain}}
	}
	key := verb.past
	if t.Open && t.ran() {
		key = verb.present
	}
	if t.Action == chat.ActionNote && (t.Failed || t.Blocked) { // nothing was noted
		key = verb.present
	}
	head = w.Say(key)
	head += strings.Repeat(" ", max(column(w)-Width(head), 2))
	return head, t.about(w)
}

// stepStatus says how a step ended, if it did not end well.
func stepStatus(w *words.Words, t step) span {
	switch {
	case t.denied:
		return span{" × " + w.Say("shell.tool.denied"), attention}
	case t.held: // the notice under it says why
		return span{" × " + w.Say("shell.tool.unrun"), attention}
	case t.cancelled:
		return span{" " + w.Say("shell.tool.cancelled"), dim}
	case t.Blocked: // it did not run, so it did not fail
		return span{" × " + w.Say("shell.tool.blocked"), attention}
	case t.Failed && t.Action == chat.ActionNote:
		return span{" × " + w.Say("shell.tool.unsaved"), attention}
	case t.Failed:
		return span{" × " + w.Say("shell.tool.failed"), attention}
	case t.Open && t.waiting:
		return span{" …", dim}
	}
	return span{}
}

// stepRow is the row that tells a step: lit, and with how long it has run, while
// it does.
func stepRow(s scene, t step) line {
	w := s.words
	col := column(w)
	head, said := stepHead(w, t)
	if t.ofWeb() || t.Action == chat.ActionLocate { // its verb may be wider than the column
		col = max(col, Width(head))
	}
	row := line{spans: append(append([]span{{head, dim}}, said...), stepStatus(w, t)), hang: col, right: right(t.results(w))}
	if said := t.webStatus(w); said != "" { // at the end, in place of the results
		row.spans = row.spans[:len(row.spans)-1]
		row.right = []span{{"× " + said, attention}}
	}
	if !t.running() {
		return row
	}
	row.spans = []span{{"▌ ", live}, {head, live}}
	for _, sp := range said {
		if sp.style == plain {
			sp.style = bold
		}
		row.spans = append(row.spans, sp)
	}
	row.hang, row.lead = col+2, 2
	if from := t.began(); !from.IsZero() && !s.now.IsZero() {
		row.right = []span{{elapsed(w, s.now.Sub(from), true), plain}}
	}
	return row
}

// stepPrinted is what of the output of a step is shown under it, and whether it
// is its start and not its end. What a tool that never ran says is for the model.
func stepPrinted(t step) (printed []string, first bool) {
	switch {
	case t.denied:
		printed = lines(t.answer.Value)
	case t.held || t.answer.Cancelled:
	case t.Action == chat.ActionRead || t.Action == chat.ActionSearch || t.Action == chat.ActionLocate || t.Action == chat.ActionEdit || t.Action == chat.ActionNote:
		switch {
		case t.Failed || t.Blocked && !t.cancelled:
			printed = lines(t.Text)
		case !t.Open && t.ran() && t.found():
			printed, first = lines(t.Text), true
		}
	default:
		printed = lines(t.Text)
	}
	return printed, first
}

// unread is the count of an output the model did not read whole, nil if it did.
func unread(it chat.Item) *chat.Output {
	if o := it.Output; o != nil && o.Total > o.Read {
		return o
	}
	return nil
}

// stepOutput draws what a step wrote under its row: a few lines of it, and a
// notice of those left out. Of an output the model got trimmed, those that tell
// the most and how many it did not read.
func stepOutput(s scene, t step, open bool, printed []string, first bool) []line {
	var out []line
	w, running, col := s.words, t.running(), column(s.words)
	add := func(l string, cut bool) {
		if running {
			out = append(out, line{spans: []span{{"▌ ", live}, {strings.Repeat(" ", col) + l, dim}}, hang: col + 2, lead: col + 2, cut: cut})
			return
		}
		out = append(out, line{spans: []span{{"  " + l, dim}}, hang: 2, lead: 2, cut: cut})
	}
	// why it did not run is read whole, and so is what was opened
	hidden, whole := len(printed)-outputLines, t.denied || t.Blocked || open
	if t.denied || open || hidden == 1 { // one left takes the row of its notice
		hidden = 0
	}
	more := func(said string) { add(s.long(said), false) }
	if o := unread(t.Item); o != nil && !open {
		for _, l := range lines(strings.Join(o.Shown, "\n")) {
			add(l, true)
		}
		more(w.Say("shell.tool.more", "n", o.Total-o.Read))
		return out
	}
	switch {
	case hidden <= 0:
	case first:
		printed = printed[:outputLines]
	default:
		more(w.Say("shell.tool.earlier", "n", hidden))
		printed = printed[hidden:]
	}
	for _, l := range printed {
		add(l, !whole)
	}
	if first && hidden > 0 {
		more(w.Say("shell.tool.more", "n", hidden))
	}
	return out
}

// placesOf are the places to be shown under a search of them: none while it goes
// on or if it could not.
func placesOf(it chat.Item) []chat.Place {
	if it.Action != chat.ActionLocate || it.Open || it.Failed {
		return nil
	}
	return it.Places
}

// placeLines draws the places of a search under its row, in two columns: where
// and what there is. Folded, the first ones and a notice of the rest.
func placeLines(s scene, places []chat.Place, open bool) []line {
	hidden := len(places) - outputLines
	if open || hidden == 1 { // one left takes the row of its notice
		hidden = 0
	}
	if hidden > 0 {
		places = places[:outputLines]
	}
	wide := 0
	at := make([]string, len(places))
	for i, p := range places {
		at[i] = oneLine(p.Path) + ":" + strconv.Itoa(p.Line)
		wide = max(wide, Width(at[i]))
	}
	var out []line
	add := func(said string, cut bool) {
		out = append(out, line{spans: []span{{"  " + said, dim}}, hang: 2, lead: 2, cut: cut})
	}
	for i, p := range places {
		add(at[i]+strings.Repeat(" ", wide-Width(at[i])+columnGap)+oneLine(p.What), true)
	}
	if hidden > 0 {
		add(s.long(s.words.Say("shell.tool.more", "n", hidden)), false)
	}
	return out
}
