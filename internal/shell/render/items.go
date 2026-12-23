package render

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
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

// itemLines draws an item. current is the id of the question that is being
// answered, and brief is for a question, at i or of the tool at i, whose whole
// text is already in the history.
func itemLines(c chat.Chat, i int, current string, brief bool) []line {
	it := c.Items[i]
	var out []line
	switch it.Kind {
	case chat.KindUser:
		lead := "> "
		for _, l := range lines(it.Text) {
			out = append(out, line{spans: []span{{lead, bold}, {l, bold}}, hang: 2})
			lead = "  "
		}
	case chat.KindText:
		if s := strings.Trim(Clean(it.Text), "\n"); s != "" {
			out = markdown(s)
		}
	case chat.KindThinking: // only while it goes on
		if l := lines(it.Text); !final(c, i) && len(l) > 0 {
			out = []line{{spans: []span{{"pensando: " + l[len(l)-1], dim}}, cut: true}}
		}
	case chat.KindTool:
		k := permissionOf(c, i)
		switch {
		case k < 0:
			out = toolLines(it, nil)
		case c.Items[k].Open && c.Items[k].ID == current: // in place of the row
			if !brief {
				out = questionLines(c.Items[k], false)
			}
		default:
			out = toolLines(it, &c.Items[k])
		}
	case chat.KindQuestion:
		switch {
		case it.Question == nil || it.Question.Kind != chat.AskPermission:
			out = questionLines(it, brief)
		case toolOf(c, i) < 0 && (!it.Open || it.ID == current):
			out = questionLines(it, brief)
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
			out = troubleLines(it.Trouble, it.Text)
			break
		}
		out = noticeLines(it.Text, st)
	case chat.KindCompacted:
		out = []line{text("— Se compactó la charla —", dim)}
	}
	if len(out) == 0 || i == 0 {
		return out
	}
	return append([]line{{}}, out...)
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

// toolLines draws a tool. permission is the question asked for it, nil if none
// was.
func toolLines(it chat.Item, permission *chat.Item) []line {
	var answer chat.Answer
	cancelled := it.Cancelled
	if permission != nil {
		if a := permission.Answer; a != nil {
			answer = *a
		}
		cancelled = cancelled || permission.Cancelled || answer.Cancelled
	}
	denied := !answer.Cancelled && answer.Confirmed != nil && !*answer.Confirmed

	status := span{" …", dim}
	switch {
	case denied:
		status = span{" ✗ no lo permitiste", attention}
	case cancelled:
		status = span{" cancelada", dim}
	case it.Blocked: // it did not run, so it did not fail
		status = span{" ✗ bloqueada", attention}
	case it.Failed:
		status = span{" ✗ falló", attention}
	case !it.Open && it.Lines != nil:
		status = span{fmt.Sprintf(" ✓ +%d −%d", it.Lines.Added, it.Lines.Removed), plain}
	case !it.Open:
		status = span{" ✓", plain}
	}
	head := "● " + oneLine(it.Tool)
	if what := summary(it.Input); what != "" {
		head += " " + what
	}
	// the status is at the start of a long line, where the cut does not reach it
	out := []line{{spans: []span{{head, plain}, status}, hang: 2}}

	// what a tool that never ran says is for the model
	printed := lines(it.Text)
	switch {
	case denied:
		printed = lines(answer.Value)
	case answer.Cancelled:
		printed = nil
	case it.Action == chat.ActionRead || it.Action == chat.ActionSearch || it.Action == chat.ActionEdit:
		if !it.Failed && !it.Blocked || cancelled {
			printed = nil
		}
	}
	// why it did not run is read whole
	whole := denied || it.Blocked
	if hidden := len(printed) - outputLines; hidden > 0 && !denied {
		out = append(out, text("  … "+count(hidden, "línea", "líneas")+" antes", dim))
		printed = printed[hidden:]
	}
	for _, l := range printed {
		out = append(out, line{spans: []span{{"  " + l, dim}}, hang: 2, cut: !whole})
	}
	return out
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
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
	chat.TroubleLimit:   "Límite de uso",
	chat.TroubleLogin:   "Login: faltan las credenciales, están mal o vencieron",
	chat.TroubleServer:  "Falló el proveedor",
	chat.TroubleCut:     "Se cortó la conexión o el motor",
	chat.TroubleTooLong: "Demasiado largo: la charla o la respuesta no entran",
}

// TroubleWords names a kind of failure.
func TroubleWords(t chat.Trouble) string {
	if words, ok := troubles[t]; ok {
		return words
	}
	return "Error"
}

var todos = map[chat.Trouble]string{
	chat.TroubleLimit:   "Esperá un rato o cambiá de modelo con /modelo.",
	chat.TroubleLogin:   "Entrá con tu cuenta y mandá el mensaje de nuevo.",
	chat.TroubleServer:  "Mandá el mensaje de nuevo; si sigue fallando, cambiá de modelo con /modelo.",
	chat.TroubleCut:     "Mandá el mensaje de nuevo.",
	chat.TroubleTooLong: "Achicá lo que pediste, o empezá otra charla: salí con /salir y abrí nxy shell.",
}

// todo says what to do about a failure told with why. One of no known kind that
// takes more than a line brings its own instructions.
func todo(t chat.Trouble, why string) string {
	if words, ok := todos[t]; ok {
		return words
	}
	if len(lines(why)) > 1 {
		return ""
	}
	return "Mandá el mensaje de nuevo; si se repite, probá otro modelo con /modelo."
}

// Explain is a failure told in a text: what happened and what to do.
func Explain(t chat.Trouble, why string) string {
	out := TroubleWords(t) + ": " + why
	if words := todo(t, why); words != "" {
		out += "\n" + words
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
			out = append(out, line{spans: []span{{indent + part, plain}}, hang: len(indent)})
		}
	}
	return out
}

// troubleLines draws a failure: what kind it is, what was said of it and what to
// do.
func troubleLines(t chat.Trouble, why string) []line {
	out := append([]line{text(TroubleWords(t), attention)}, whyLines(why, "  ")...)
	if words := todo(t, why); words != "" {
		out = append(out, line{spans: []span{{words, attention}}})
	}
	return out
}

// endLines says how a turn that did not finish well ended.
func endLines(t chat.Turn) []line {
	switch t.Result {
	case chat.Stopped:
		return []line{{}, text("Frenado.", dim)}
	case chat.Failed:
		return append([]line{{}}, troubleLines(t.Trouble, t.Error)...)
	}
	return nil
}
