package render

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// final reports whether an item will not change any more. A block of text stays
// open until the turn ends, but nothing is added to it once something follows
// other than a notice or a question, which come in the middle of it.
func final(c chat.Chat, i int) bool {
	it := c.Items[i]
	if !it.Open {
		return true
	}
	return (it.Kind == chat.KindText || it.Kind == chat.KindThinking) &&
		slices.ContainsFunc(c.Items[i+1:], func(next chat.Item) bool {
			return next.Kind != chat.KindNotice && next.Kind != chat.KindQuestion
		})
}

// permissionOf is the index of the question that asked permission for the tool
// at i, or -1. Engines repeat the ids of calls: the search ends at the next one.
// It ends too at the next message of the person, which the engine takes once the
// calls ended, so that it does not go through the rest of a long chat.
func permissionOf(c chat.Chat, i int) int { return questionOf(c, i, asksFor) }

// stuckOf is the index of the question of a step that repeats that held the tool
// at i, or -1.
func stuckOf(c chat.Chat, i int) int { return questionOf(c, i, holds) }

// questionOf is the index of the first question after the tool at i that is of
// it, or -1.
func questionOf(c chat.Chat, i int, of func(chat.Item, string) bool) int {
	id := c.Items[i].ID
	for k := i + 1; k < len(c.Items); k++ {
		switch it := c.Items[k]; {
		case it.Kind == chat.KindUser:
			return -1
		case it.Kind == chat.KindTool && it.ID == id:
			return -1
		case it.Kind == chat.KindQuestion && of(it, id):
			return k
		}
	}
	return -1
}

// toolOf is the index of the tool the question at i asks permission for, or -1.
func toolOf(c chat.Chat, i int) int {
	q := c.Items[i]
	if q.Question == nil {
		return -1
	}
	for k := i - 1; k >= 0; k-- {
		if it := c.Items[k]; it.Kind == chat.KindTool && asksFor(q, it.ID) {
			return k
		}
	}
	return -1
}

func asksFor(q chat.Item, tool string) bool {
	return tool != "" && q.Question != nil && q.Question.Kind == chat.AskPermission && q.Question.Tool == tool
}

func holds(q chat.Item, tool string) bool {
	return tool != "" && q.Question != nil && q.Question.Kind == chat.AskStuck && q.Question.Tool == tool
}

// scene is what the items of a conversation are drawn with.
type scene struct {
	words   *words.Words
	chat    chat.Chat
	current string    // the id of the question that is being answered
	from    int       // the items before it are not shown
	now     time.Time // zero if what goes on is not to be timed
	open    folds
	live    int // the items from it on are of a turn that is not over
	// closing: what is drawn is left in the terminal, with no shell to take keys
	closing bool
}

// long adds to said the key that opens what is long, while there is one to take
// it.
func (s scene) long(said string) string {
	if s.closing {
		return said
	}
	return s.words.Say("shell.fold.long", "said", said)
}

// folds is what of the conversation was opened: all that is long, all that was
// thought, or one item.
type folds struct {
	long, thought bool
	one           int // the index of the item plus one, 0 if none
}

// unfolded reports whether all of what item i printed or changed is shown.
func (f folds) unfolded(i int) bool { return f.long || f.one == i+1 }

// blankThought reports whether nothing was thought, so nothing is shown of it.
func blankThought(it chat.Item) bool { return strings.TrimSpace(it.Text) == "" }

// thoughtLines draws what was thought at i: a row with how long it took, all of
// it if it was opened, and while it goes on its last line.
func thoughtLines(s scene, i int) []line {
	w, it := s.words, s.chat.Items[i]
	if blankThought(it) {
		return nil
	}
	over, open := final(s.chat, i), s.open.thought || s.open.one == i+1
	if !over && !open {
		l := lastLines(it.Text)
		return []line{{spans: []span{{w.Say("shell.thinking", "text", l[len(l)-1]), dim}}, cut: true}}
	}
	said := w.Say("shell.thought.untimed")
	if over && !it.Began.IsZero() && it.Ended.After(it.Began) {
		said = w.Say("shell.thought", "time", elapsed(w, it.Ended.Sub(it.Began), false))
	}
	if !open {
		if !s.closing {
			said = w.Say("shell.fold.thought", "said", said)
		}
		return []line{{spans: []span{{said, dim}}, cut: true}}
	}
	out := []line{text(said, dim)}
	for _, l := range lines(it.Text) {
		out = append(out, line{spans: []span{{"  " + l, dim}}, hang: 2, lead: 2})
	}
	return out
}

// summaryLines draws the compaction at i: a row saying it happened and how long
// its summary is, followed by the summary if it was opened.
func summaryLines(s scene, i int) []line {
	w := s.words
	said := lines(s.chat.Items[i].Text)
	if len(said) == 0 {
		return []line{text(w.Say("shell.compacted"), dim)}
	}
	if !s.open.unfolded(i) {
		folded := w.Say("shell.compacted.folded", "n", len(said))
		return []line{{spans: []span{{s.long(folded), dim}}, cut: true}}
	}
	return append([]line{text(w.Say("shell.compacted"), dim)}, markdown(strings.Trim(Clean(s.chat.Items[i].Text), "\n"))...)
}

// itemLines draws an item.
func itemLines(s scene, i int) []line {
	w, c, current := s.words, s.chat, s.current
	it := c.Items[i]
	var out []line
	switch it.Kind {
	case chat.KindUser:
		// a block of its own, with a row over and under what was said
		air := line{spans: []span{{"▌", mine}}, lead: 1, stripe: canvas.Me, air: true}
		for _, l := range lines(it.Text) {
			out = append(out, line{spans: []span{{"▌  ", mine}, {l, bold}}, hang: 3, lead: 3, stripe: canvas.Me})
		}
		if len(it.Images) > 0 {
			out = append(out, sentImages(w, it.Images))
		}
		if len(out) > 0 {
			if !it.Began.IsZero() {
				out[0].right = []span{{it.Began.Local().Format("15:04"), dim}, {"  ", plain}}
			}
			out = append(append([]line{air}, out...), air)
		}
	case chat.KindText:
		if s := strings.Trim(Clean(it.Text), "\n"); s != "" {
			out = markdown(s)
		}
	case chat.KindThinking:
		out = thoughtLines(s, i)
	case chat.KindTool:
		out = stepLines(s, i)
	case chat.KindQuestion:
		switch {
		case it.Open && it.ID == current: // it is in the box
		case it.Question == nil || it.Question.Kind != chat.AskPermission:
			out = questionLines(w, it)
		case toolOf(c, i) < 0 && !it.Open:
			out = questionLines(w, it)
		}
	case chat.KindNotice:
		st := plain
		switch it.Level {
		case "warning", "error":
			st = attention
		case "note": // to be known, not to be looked at
			st = dim
		}
		if it.Trouble != "" {
			out = troubleLines(w, it.Trouble, it.Text, false)
			break
		}
		out = noticeLines(it.Text, st)
	case chat.KindCompacted:
		out = summaryLines(s, i)
	}
	if len(out) == 0 || i == 0 || looked(c, i) && follows(c, i, s.from) {
		return out
	}
	return append([]line{{}}, out...)
}

// looked reports whether item i is a step that only looked at something and
// ended well: those in a row go with no room between them.
func looked(c chat.Chat, i int) bool {
	if c.Items[i].Kind != chat.KindTool {
		return false
	}
	t := stepOf(c, i)
	// a page of the web read with nothing under its row
	page := t.Action == chat.ActionWebRead && t.webReason() == "" && (t.Web == nil || len(t.Web.Pages) < 2)
	return (t.Action == chat.ActionRead || t.Action == chat.ActionSearch && !t.found() || page) && !t.Open && !t.Failed && t.ran()
}

// follows reports whether what is drawn before item i is one of those steps.
func follows(c chat.Chat, i, from int) bool {
	for k := i - 1; k >= from && k >= 0; k-- {
		if !silent(c, k) {
			return looked(c, k)
		}
	}
	return false
}

// lastLines are the lines of the end of a text, of which only the last one is
// needed: the rest of a long one is not gone through.
func lastLines(s string) []string {
	end := strings.TrimRight(s, "\r\n")
	if l := lines(end[strings.LastIndexAny(end, "\r\n")+1:]); len(l) > 0 {
		return l
	}
	return lines(s)
}

// lines are those of a text of someone else, without the empty ones at the ends.
func lines(s string) []string {
	s = strings.Trim(Clean(s), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// noticeLines are those of a notice of no kind of failure, where a command goes
// by itself and whole, like in the failures.
func noticeLines(s string, st style) []line {
	if lines(s) == nil {
		return nil
	}
	var out []line
	for _, l := range strings.Split(strings.Trim(s, "\n"), "\n") {
		if command, ok := strings.CutPrefix(l, chat.Command); ok {
			out = append(out, line{spans: []span{{Clean(command), plain}}, whole: true})
			continue
		}
		for _, part := range strings.Split(Clean(l), "\n") {
			out = append(out, text(part, st))
		}
	}
	return out
}

// summary says in one line what a tool was asked to do.
func summary(input json.RawMessage) string {
	var in map[string]any
	if json.Unmarshal(input, &in) != nil {
		return ""
	}
	field := func(name string) string {
		s, _ := in[name].(string)
		return oneLine(visible(s)) // what is going to run, whole
	}
	out := field("command")
	if out == "" {
		path := field("path")
		if path == "" {
			path = field("file_path")
		}
		out = strings.TrimSpace(field("pattern") + " " + path)
	}
	if out == "" && len(in) > 0 {
		out = oneLine(visible(string(input)))
	}
	return cut(out)
}

// summed is a text in one line, as a tool shows what it was given.
func summed(text string) string { return cut(oneLine(visible(text))) }

// cut keeps of a line what fits in the one of a tool.
func cut(line string) string {
	if r := []rune(line); len(r) > summaryMax {
		return string(r[:summaryMax]) + "…"
	}
	return line
}

var troubles = map[chat.Trouble]string{
	chat.TroubleLimit:   "shell.trouble.limit",
	chat.TroubleLogin:   "shell.trouble.login",
	chat.TroubleServer:  "shell.trouble.server",
	chat.TroubleCut:     "shell.trouble.cut",
	chat.TroubleTooLong: "shell.trouble.too_long",
	chat.TroubleCredits: "shell.trouble.credits",
}

// TroubleWords names a kind of failure.
func TroubleWords(w *words.Words, t chat.Trouble) string {
	if key, ok := troubles[t]; ok {
		return w.Say(key)
	}
	return w.Say("shell.trouble.other")
}

// todos are the keys of what to do: without and with the key that tries again.
var todos = map[chat.Trouble][2]string{
	chat.TroubleLimit:   {"shell.todo.limit", "shell.todo.limit.again"},
	chat.TroubleLogin:   {"shell.todo.login", "shell.todo.login.again"},
	chat.TroubleServer:  {"shell.todo.server", "shell.todo.server.again"},
	chat.TroubleCut:     {"shell.todo.cut", "shell.todo.cut.again"},
	chat.TroubleTooLong: {"shell.todo.too_long", "shell.todo.too_long.again"},
	chat.TroubleCredits: {"shell.todo.credits", "shell.todo.credits.again"},
}

// todo says what to do about a failure told with why. One of no known kind that
// takes more than a line brings its own instructions. again: it is that of a turn
// that can be tried again with a key.
func todo(w *words.Words, t chat.Trouble, why string, again bool) string {
	keys, ok := todos[t]
	if !ok {
		if len(lines(why)) > 1 {
			return ""
		}
		keys = [2]string{"shell.todo.other", "shell.todo.other.again"}
	}
	if again {
		return w.Say(keys[1])
	}
	return w.Say(keys[0])
}

// lastAsked is the last message of the person, if there is any.
func lastAsked(c chat.Chat) (string, bool) {
	for i := len(c.Items) - 1; i >= 0; i-- {
		if c.Items[i].Kind == chat.KindUser {
			return c.Items[i].Text, true
		}
	}
	return "", false
}

// Retryable is the message to send to try again the last turn, if it failed and
// nothing goes on.
func Retryable(c chat.Chat) (string, bool) {
	if c.Turn.Running || c.Turn.Result != chat.Failed || c.Retry != nil || c.Compacting {
		return "", false
	}
	return lastAsked(c)
}

// Explain is a failure told in a text: what happened and what to do.
func Explain(w *words.Words, t chat.Trouble, why string) string {
	out := TroubleWords(w, t) + ": " + why
	if next := todo(w, t, why, false); next != "" {
		out += "\n" + next
	}
	return out
}

// whyLines are those of the text of a failure, where a command goes by itself
// and whole.
func whyLines(why string, indent string) []line {
	var out []line
	for _, l := range strings.Split(strings.Trim(why, "\n"), "\n") {
		if command, ok := strings.CutPrefix(l, chat.Command); ok {
			out = append(out, line{spans: []span{{Clean(command), plain}}, whole: true})
			continue
		}
		for _, part := range lines(l) {
			out = append(out, line{spans: []span{{indent + part, plain}}, hang: len(indent), lead: len(indent)})
		}
	}
	return out
}

// troubleLines draws a failure: what kind it is, what was said of it and what to
// do.
func troubleLines(w *words.Words, t chat.Trouble, why string, again bool) []line {
	out := append([]line{text(TroubleWords(w, t), attention)}, whyLines(why, "  ")...)
	if next := todo(w, t, why, again); next != "" {
		out = append(out, line{spans: []span{{next, attention}}, retry: again})
	}
	return out
}

// endLines says how a turn that did not finish well ended, and closes one that
// is known to have taken some time. again: there is a message to try it with.
func endLines(w *words.Words, t chat.Turn, again bool) []line {
	var out []line
	switch t.Result {
	case chat.Stopped:
		out = []line{{}, text(w.Say("shell.turn.stopped"), dim)}
	case chat.Failed:
		out = append([]line{{}}, troubleLines(w, t.Trouble, t.Error, again)...)
	}
	if !t.Began.IsZero() && !t.Ended.IsZero() {
		took := elapsed(w, t.Ended.Sub(t.Began), false)
		out = append(out, line{}, line{spans: []span{{took + " ", dim}}, fill: true})
	}
	return out
}
