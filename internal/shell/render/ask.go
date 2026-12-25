package render

import (
	"bytes"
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
	Selected int    // option chosen and not sent yet, from 1; 0 for none
	Message  bool   // a message is being written, which does not answer
	Number   int    // place of the question among the open ones, from 1
	Total    int    // open questions
	Text     string // what is being written as the answer or the reason
	Cursor   int    // byte of Text the cursor is before
}

// Choices are what a question can be answered with by choosing: none for one
// that is answered writing.
func Choices(w *words.Words, q chat.Ask) []string {
	switch q.Kind {
	case chat.AskSelect:
		return q.Options
	case chat.AskConfirm:
		return []string{w.Say("shell.ask.yes"), w.Say("shell.ask.no")}
	case chat.AskPermission:
		no := w.Say("shell.ask.deny")
		switch {
		case q.Covers != chat.CoversOnce:
			return []string{w.Say("shell.ask.this_time"), forTheChat(w, q), no}
		case q.Secret != "":
			return []string{w.Say("shell.ask.this_time"), no}
		}
		return []string{forTheChat(w, q), no}
	}
	return nil
}

// forTheChat is the yes for the whole chat, saying what it allows without
// asking again.
func forTheChat(w *words.Words, q chat.Ask) string {
	switch q.Covers {
	case chat.CoversProject:
		return w.Say("shell.ask.chat.project")
	case chat.CoversFile:
		file := visible(q.File)
		if strings.ContainsAny(file, "\n\t") { // it would draw rows that look like options
			file = strconv.Quote(q.File)
		}
		return w.Say("shell.ask.chat.file", "file", file)
	case chat.CoversCommand:
		return w.Say("shell.ask.chat.command")
	case chat.CoversCall:
		return w.Say("shell.ask.chat.call")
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

// writing reports whether the box holds the answer instead of the message.
func writing(v View) bool {
	q := asked(v)
	return q != nil && (q.Kind == chat.AskInput || q.Kind == chat.AskEditor)
}

// why reports whether the no of a permission is chosen, and so its row takes the
// reason.
func why(v View) bool {
	q := asked(v)
	return q != nil && q.Kind == chat.AskPermission && v.Ask.Selected == len(Choices(v.Words, *q))
}

// counted says which of the open questions is the current one, if there are more.
func counted(v View) string {
	if v.Ask.Total < 2 {
		return ""
	}
	return v.Words.Say("shell.ask.count", "number", v.Ask.Number, "total", v.Ask.Total)
}

// askKeys are the keys of a permission, as keyRow takes them.
func askKeys(v View) string {
	digits := "1 2"
	if len(Choices(v.Words, *asked(v))) > 2 {
		digits = "1 2 3"
	}
	out := v.Words.Say("shell.ask.keys", "numbers", digits)
	if why(v) {
		out = v.Words.Say("shell.ask.keys_why")
	}
	if v.Ask.Total > 1 {
		out += " · " + v.Words.Say("shell.ask.keys.next")
	}
	return out + " · " + v.Words.Say("shell.ask.keys.stop")
}

// reasonMark is what goes before the reason, on the row of the no.
func reasonMark(v View) []span {
	n := v.Ask.Selected
	return []span{{"› ", live}, {fmt.Sprintf("%d  ", n), dim}, {v.Words.Say("shell.ask.deny"), bold}, {"   ", plain}}
}

// reasonRows are those of the no once chosen, with the reason being written in
// them, or what may be written, and where the cursor is in them.
func reasonRows(v View, width int, noColor bool) (out []row, at, col int) {
	mark := reasonMark(v)
	lead := 0
	for _, s := range mark {
		lead += Width(s.text)
	}
	if v.Ask.Text == "" {
		hint := line{spans: append(mark, span{v.Words.Say("shell.ask.why"), dim}), hang: lead}
		return wrap(hint, width, noColor), 0, min(lead, width-1)
	}
	head := wrap(line{spans: mark, cut: true}, width, noColor)[0]
	// without room beside the mark, the reason goes under it
	beside := width-lead >= 8
	if !beside {
		lead = 5
	}
	rows, at, col := boxRows(v.Ask.Text, v.Ask.Cursor, max(width-lead, 1), noColor)
	for i, r := range rows {
		if beside && i == 0 {
			out = append(out, append(slices.Clip(head), r[1:]...))
			continue
		}
		out = append(out, indented(r[1:], lead))
	}
	if !beside {
		return append([]row{head}, out...), at + 1, col - 2 + lead
	}
	return out, at, col - 2 + lead
}

// askParts say how to answer the open question, under what it asks: the options
// with what is to be known before choosing, which of them is chosen, -1 for
// none, and how to do it, nil for nothing or for a permission, whose keys go
// apart.
func askParts(v View) (out []line, chosen int, how *line) {
	chosen = -1
	q := asked(v)
	if q == nil {
		return nil, chosen, nil
	}
	told := func(key string) ([]line, int, *line) {
		l := text(v.Words.Say(key), attention)
		return nil, -1, &l
	}
	switch {
	case q.Kind == chat.AskInput:
		return told("shell.ask.input")
	case q.Kind == chat.AskEditor:
		return told("shell.ask.editor")
	}
	choices := Choices(v.Words, *q)
	n := v.Ask.Selected
	switch q.Kind {
	case chat.AskSelect: // the options are with the question, and may be many
		if n > 0 && n <= len(choices) {
			chosen = 0
			out = append(out, line{spans: []span{{v.Words.Say("shell.ask.chosen", "number", n, "option", oneLine(choices[n-1])), bold}}, cut: true})
		}
	default:
		if q.Secret != "" {
			file := oneLine(visible(q.Secret))
			warning := v.Words.Say("shell.ask.secret.tool", "file", file)
			if q.Title == "bash" {
				warning = v.Words.Say("shell.ask.secret.command", "file", file)
			}
			out = append(out, line{spans: []span{{warning, attention}}, hang: 2})
		}
		for i, c := range choices {
			lead, st := span{"  ", plain}, plain
			if i+1 == n {
				lead, st, chosen = span{"› ", live}, bold, len(out)
			}
			if q.Kind != chat.AskPermission {
				out = append(out, line{spans: []span{lead, {fmt.Sprintf("%d. %s", i+1, c), st}}, hang: 5})
				continue
			}
			spans := []span{lead, {fmt.Sprintf("%d  ", i+1), dim}, {c, st}}
			if i == len(choices)-1 {
				spans = append(spans, span{"   " + v.Words.Say("shell.ask.why"), dim})
			}
			out = append(out, line{spans: spans, hang: 5})
		}
	}
	said := line{spans: []span{{v.Words.Say("shell.ask.how"), dim}}, cut: true}
	switch {
	case v.Ask.Message:
		said = text(v.Words.Say("shell.ask.queued"), attention)
	case q.Kind == chat.AskPermission:
		return out, chosen, nil
	}
	return out, chosen, &said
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
	case *a.Confirmed && a.Always:
		return w.Say("shell.answer.always")
	case *a.Confirmed:
		return w.Say("shell.ask.yes")
	case a.Value != "":
		return w.Say("shell.answer.no_why", "reason", oneLine(a.Value))
	}
	return w.Say("shell.ask.no")
}
