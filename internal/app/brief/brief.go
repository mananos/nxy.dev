// Package brief is what a chat of the shell knows from the start, the
// instructions of nxy and the memory of the project, and what it does with that
// memory afterwards.
package brief

import (
	"cmp"
	"context"
	_ "embed"
	"slices"
	"strings"
	"text/template"

	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// maxText is the most bytes of the whole starting text.
const maxText = 12000

//go:embed instructions.md
var instructions string

//go:embed alone.md
var forgetful string

//go:embed memory.md
var layout string

var page = template.Must(template.New("").Parse(unix(layout)))

// unix drops the carriage returns a checkout may add, which would count.
func unix(s string) string { return strings.ReplaceAll(s, "\r", "") }

// Instructions are the ones nxy gives the model, in English.
func Instructions() string { return strings.TrimSpace(unix(instructions)) }

// withoutMemory are the instructions of a chat that has no memory, and so none
// of its tools.
func withoutMemory() string { return strings.TrimSpace(unix(forgetful)) }

type sections struct {
	Instructions, Precedence string
	Rules, Global, Learnings []string
	Left                     int
}

func (s sections) render() (string, error) {
	var b strings.Builder
	if err := page.Execute(&b, s); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

// Text is the starting text of a new chat: the instructions, the rules of the
// repo, the global ones and the learnings, one line each and within maxText;
// what does not fit is counted. It counts a delivery of each rule it carries.
// When the memory cannot be read it gives instructions alone, and why: those of
// a chat without memory if it cannot even be opened, which leaves it without
// the tools.
func (m Memory) Text(ctx context.Context) (string, error) {
	if m.Open == nil {
		return withoutMemory(), nil
	}
	var text string
	opened := false
	err := m.with(ctx, func(s Store) error {
		opened = true
		l, err := m.list(ctx, s)
		if err != nil {
			return err
		}
		var ids []string
		text, ids, err = compose(l)
		if err != nil {
			return err
		}
		// a counter that cannot be written does not leave the chat without memory
		_ = s.CountDeliveries(ctx, ids)
		return nil
	})
	switch {
	case err == nil:
		return text, nil
	case opened:
		return Instructions(), err
	}
	return withoutMemory(), err
}

// compose puts the memory after the instructions and returns the ids of the
// rules that got in.
func compose(l Listing) (string, []string, error) {
	global := memory.GlobalFor(l.GlobalRules, memory.RoleMain, nil, true)
	learnings := slices.Concat(l.Learnings, l.GlobalLearnings)
	slices.SortFunc(learnings, func(a, b memory.Learning) int {
		return cmp.Or(cmp.Compare(b.Seen, a.Seen), cmp.Compare(a.ID, b.ID))
	})
	byAge := func(a, b memory.Rule) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
	}
	rules := slices.Clone(l.Rules)
	slices.SortFunc(rules, byAge)
	slices.SortFunc(global, byAge)

	s := sections{Instructions: Instructions(), Precedence: memory.GlobalPrecedence}
	// the room left once every heading and closing line is there
	frame := s
	frame.Rules, frame.Global, frame.Learnings = []string{""}, []string{""}, []string{""}
	frame.Left = len(rules) + len(global) + len(learnings)
	framed, err := frame.render()
	if err != nil {
		return "", nil, err
	}
	room := maxText - len(framed)

	add := func(into *[]string, short, text string) bool {
		line := short + ": " + strings.Join(strings.Fields(text), " ")
		if len(line)+1 > room {
			s.Left++
			return false
		}
		room -= len(line) + 1
		*into = append(*into, line)
		return true
	}
	var ids []string
	cut := false
	for _, r := range rules {
		if add(&s.Rules, r.Short, r.Text) {
			ids = append(ids, r.ID)
		} else {
			cut = true
		}
	}
	// once a rule of the repo is left out, nothing of a lower rank takes its place
	for _, r := range global {
		switch {
		case cut:
			s.Left++
		case add(&s.Global, r.Short, r.Text):
			ids = append(ids, r.ID)
		default:
			cut = true
		}
	}
	for _, a := range learnings {
		if cut {
			s.Left++
			continue
		}
		cut = !add(&s.Learnings, a.Short, a.Text)
	}
	text, err := s.render()
	return text, ids, err
}
