package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// outputLines is how much of the output of a tool is shown: its end, which is
// where it says how it went.
const outputLines = 5

// final reports whether an item will not change any more. A block of text stays
// open until the turn ends, but nothing is added to it once something follows.
func final(c chat.Chat, i int) bool {
	it := c.Items[i]
	return !it.Open || (it.Kind == chat.KindText || it.Kind == chat.KindThinking) && i < len(c.Items)-1
}

// itemLines draws an item. brief is for a question whose whole text is already
// in the history.
func itemLines(c chat.Chat, i int, brief bool) []line {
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
		out = toolLines(it)
	case chat.KindQuestion:
		out = questionLines(it, brief)
	case chat.KindNotice:
		st := plain
		if it.Level == "warning" || it.Level == "error" {
			st = attention
		}
		for _, l := range lines(it.Text) {
			out = append(out, text(l, st))
		}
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

func toolLines(it chat.Item) []line {
	status := span{" …", dim}
	switch {
	case it.Cancelled:
		status = span{" cancelada", dim}
	case it.Failed:
		status = span{" ✗ falló", attention}
	case !it.Open:
		status = span{" ✓", plain}
	}
	head := "● " + oneLine(it.Tool)
	if what := summary(it.Input); what != "" {
		head += " " + what
	}
	// the status is at the start of a long line, where the cut does not reach it
	out := []line{{spans: []span{{head, plain}, status}, hang: 2}}
	printed := lines(it.Text)
	if hidden := len(printed) - outputLines; hidden > 0 {
		out = append(out, text("  … "+count(hidden, "línea", "líneas")+" antes", dim))
		printed = printed[hidden:]
	}
	for _, l := range printed {
		out = append(out, line{spans: []span{{"  " + l, dim}}, cut: true})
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
		return oneLine(s)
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
		out = oneLine(string(input))
	}
	if r := []rune(out); len(r) > summaryMax {
		out = string(r[:summaryMax]) + "…"
	}
	return out
}

// questionLines shows the whole of what is asked: nothing is allowed unseen.
func questionLines(it chat.Item, brief bool) []line {
	q := it.Question
	if q == nil {
		return nil
	}
	title := oneLine(q.Title)
	if q.Kind == chat.AskPermission {
		title = "Permiso para " + title
	}
	out := []line{text(title, attention)}
	if !brief {
		for _, l := range lines(q.Message) {
			out = append(out, line{spans: []span{{"  " + l, plain}}, hang: 2})
		}
		for n, o := range q.Options {
			out = append(out, line{spans: []span{{fmt.Sprintf("  %d. %s", n+1, oneLine(o)), plain}}, hang: 5})
		}
		if q.Placeholder != "" && it.Open {
			out = append(out, text("  "+oneLine(q.Placeholder), dim))
		}
	}
	if answer := answered(it); answer != "" {
		out = append(out, line{spans: []span{{"  → " + answer, dim}}, hang: 4})
	}
	return out
}

func answered(it chat.Item) string {
	a := it.Answer
	switch {
	case it.Cancelled || a != nil && a.Cancelled:
		return "cancelada"
	case a == nil:
		return ""
	case a.Confirmed == nil:
		return oneLine(a.Value)
	case *a.Confirmed && a.Always:
		return "sí en esta charla"
	case *a.Confirmed:
		return "sí"
	case a.Value != "":
		return "no: " + oneLine(a.Value)
	}
	return "no"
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

// endLines says how a turn that did not finish well ended.
func endLines(t chat.Turn) []line {
	switch t.Result {
	case chat.Stopped:
		return []line{{}, text("Frenado.", dim)}
	case chat.Failed:
		out := []line{{}, text(TroubleWords(t.Trouble), attention)}
		for _, l := range lines(t.Error) {
			out = append(out, line{spans: []span{{"  " + l, plain}}, hang: 2})
		}
		return out
	}
	return nil
}
