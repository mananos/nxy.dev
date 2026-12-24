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
	Reason   bool   // the reason of a no is being written
	Message  bool   // a message is being written, which does not answer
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
		no := w.Say("shell.ask.no_why")
		switch {
		case q.Covers != chat.CoversOnce:
			return []string{w.Say("shell.ask.yes"), forTheChat(w, q), no}
		case q.Secret != "":
			return []string{w.Say("shell.ask.yes"), no}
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
	if v.Ask == nil {
		return nil
	}
	for _, it := range v.Chat.Items {
		if it.Kind == chat.KindQuestion && it.Open && it.ID == v.Ask.ID {
			return it.Question
		}
	}
	return nil
}

// writing reports whether the box holds the answer instead of the message.
func writing(v View) bool {
	q := asked(v)
	return q != nil && (v.Ask.Reason || q.Kind == chat.AskInput || q.Kind == chat.AskEditor)
}

// askLines say how to answer the open question, right above the box.
func askLines(v View) []line {
	q := asked(v)
	if q == nil {
		return nil
	}
	switch {
	case v.Ask.Reason:
		return []line{text(v.Words.Say("shell.ask.reason"), attention)}
	case q.Kind == chat.AskInput:
		return []line{text(v.Words.Say("shell.ask.input"), attention)}
	case q.Kind == chat.AskEditor:
		return []line{text(v.Words.Say("shell.ask.editor"), attention)}
	}
	var out []line
	choices := Choices(v.Words, *q)
	n := v.Ask.Selected
	switch q.Kind {
	case chat.AskSelect: // the options are with the question, and may be many
		if n > 0 && n <= len(choices) {
			out = append(out, line{spans: []span{{v.Words.Say("shell.ask.chosen", "number", n, "option", oneLine(choices[n-1])), bold}}, cut: true})
		}
	default:
		if q.Kind == chat.AskPermission && v.inHistory {
			// it is up in the history: which one is asked about
			out = append(out, line{spans: []span{{v.Words.Say("shell.ask.allow", "title", oneLine(q.Title), "what", about(*q)), attention}}, cut: true})
		}
		if q.Secret != "" {
			file := oneLine(visible(q.Secret))
			warning := v.Words.Say("shell.ask.secret.tool", "file", file)
			if q.Title == "bash" {
				warning = v.Words.Say("shell.ask.secret.command", "file", file)
			}
			out = append(out, line{spans: []span{{warning, attention}}, hang: 2})
		}
		for i, c := range choices {
			lead, st := "  ", plain
			if i+1 == n {
				lead, st = "→ ", bold
			}
			out = append(out, line{spans: []span{{fmt.Sprintf("%s%d. %s", lead, i+1, c), st}}, hang: 5})
		}
	}
	how := line{spans: []span{{v.Words.Say("shell.ask.how"), dim}}, cut: true}
	if v.Ask.Message {
		how = text(v.Words.Say("shell.ask.queued"), attention)
	}
	return append(out, how)
}

// about says in one line what a permission is asked for.
func about(q chat.Ask) string {
	if q.Title != "bash" {
		if s := summary(json.RawMessage(q.Message)); s != "" {
			return s
		}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(visible(q.Message)), "\n")
	return oneLine(first)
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
func questionLines(w *words.Words, it chat.Item, brief bool) []line {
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
	if !brief {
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
