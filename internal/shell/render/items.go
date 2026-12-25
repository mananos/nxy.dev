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

// outputLines is how much of the output of a tool is shown: its end, which is
// where it says how it went.
const outputLines = 5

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
func permissionOf(c chat.Chat, i int) int {
	id := c.Items[i].ID
	for k := i + 1; k < len(c.Items); k++ {
		switch it := c.Items[k]; {
		case it.Kind == chat.KindTool && it.ID == id:
			return -1
		case it.Kind == chat.KindQuestion && asksFor(it, id):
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

// scene is what the items of a conversation are drawn with.
type scene struct {
	words   *words.Words
	chat    chat.Chat
	current string    // the id of the question that is being answered
	from    int       // the items before it are not shown
	now     time.Time // zero if what goes on is not to be timed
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
	case chat.KindThinking: // only while it goes on
		if l := lastLines(it.Text); !final(c, i) && len(l) > 0 {
			out = []line{{spans: []span{{w.Say("shell.thinking", "text", l[len(l)-1]), dim}}, cut: true}}
		}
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
			out = troubleLines(w, it.Trouble, it.Text)
			break
		}
		out = noticeLines(it.Text, st)
	case chat.KindCompacted:
		out = []line{text(w.Say("shell.compacted"), dim)}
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
	return (t.Action == chat.ActionRead || t.Action == chat.ActionSearch) && !t.Open && !t.Failed && t.ran()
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

// summaryMax keeps the line of a tool short whatever it was given.
const summaryMax = 200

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
	if r := []rune(out); len(r) > summaryMax {
		out = string(r[:summaryMax]) + "…"
	}
	return out
}

var troubles = map[chat.Trouble]string{
	chat.TroubleLimit:   "shell.trouble.limit",
	chat.TroubleLogin:   "shell.trouble.login",
	chat.TroubleServer:  "shell.trouble.server",
	chat.TroubleCut:     "shell.trouble.cut",
	chat.TroubleTooLong: "shell.trouble.too_long",
}

// TroubleWords names a kind of failure.
func TroubleWords(w *words.Words, t chat.Trouble) string {
	if key, ok := troubles[t]; ok {
		return w.Say(key)
	}
	return w.Say("shell.trouble.other")
}

var todos = map[chat.Trouble]string{
	chat.TroubleLimit:   "shell.todo.limit",
	chat.TroubleLogin:   "shell.todo.login",
	chat.TroubleServer:  "shell.todo.server",
	chat.TroubleCut:     "shell.todo.cut",
	chat.TroubleTooLong: "shell.todo.too_long",
}

// todo says what to do about a failure told with why. One of no known kind that
// takes more than a line brings its own instructions.
func todo(w *words.Words, t chat.Trouble, why string) string {
	if key, ok := todos[t]; ok {
		return w.Say(key)
	}
	if len(lines(why)) > 1 {
		return ""
	}
	return w.Say("shell.todo.other")
}

// Explain is a failure told in a text: what happened and what to do.
func Explain(w *words.Words, t chat.Trouble, why string) string {
	out := TroubleWords(w, t) + ": " + why
	if next := todo(w, t, why); next != "" {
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
func troubleLines(w *words.Words, t chat.Trouble, why string) []line {
	out := append([]line{text(TroubleWords(w, t), attention)}, whyLines(why, "  ")...)
	if next := todo(w, t, why); next != "" {
		out = append(out, line{spans: []span{{next, attention}}})
	}
	return out
}

// endLines says how a turn that did not finish well ended, and closes one that
// is known to have taken some time.
func endLines(w *words.Words, t chat.Turn) []line {
	var out []line
	switch t.Result {
	case chat.Stopped:
		out = []line{{}, text(w.Say("shell.turn.stopped"), dim)}
	case chat.Failed:
		out = append([]line{{}}, troubleLines(w, t.Trouble, t.Error)...)
	}
	if !t.Began.IsZero() && !t.Ended.IsZero() {
		took := elapsed(w, t.Ended.Sub(t.Began), false)
		out = append(out, line{}, line{spans: []span{{took + " ", dim}}, fill: true})
	}
	return out
}
