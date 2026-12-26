package brief

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The most letters of what the model saves.
const (
	maxLearning = 300
	maxRule     = 500
)

// Why there is no memory: what opens the Store gives one of these.
var (
	ErrNone  = words.NewFault("memory.none")
	ErrNewer = words.NewFault("memory.newer")
	ErrOlder = words.NewFault("memory.older")
)

// Store is what the shell needs from the memory, open for one operation.
type Store interface {
	Rules(ctx context.Context, repo string) ([]memory.Rule, error)
	GlobalRules(ctx context.Context) ([]memory.Rule, error)
	Learnings(ctx context.Context, repo string) ([]memory.Learning, error)
	CountDeliveries(ctx context.Context, ids []string) error
	AddLearning(ctx context.Context, l memory.Learning) (memory.Learning, error)
	AddRule(ctx context.Context, r memory.Rule) (memory.Rule, error)
	Search(ctx context.Context, repo string, all bool, q string, limit int) ([]memory.Hit, error)
	DeleteMemory(ctx context.Context, ref string) (string, error)
	Close() error
}

// Memory is the memory of one repo. The zero value has none.
type Memory struct {
	// Open opens the memory; each operation opens it and closes it.
	Open func(ctx context.Context) (Store, error)
	// Repo is the key of the repo of the chat.
	Repo string
}

// Listing is what /memory shows.
type Listing struct {
	Rules           []memory.Rule
	GlobalRules     []memory.Rule
	GlobalLearnings []memory.Learning
	Learnings       []memory.Learning
}

func (m Memory) with(ctx context.Context, do func(Store) error) error {
	if m.Open == nil {
		return ErrNone
	}
	s, err := m.Open(ctx)
	if err != nil {
		return err
	}
	defer s.Close()
	return said(do(s))
}

// said turns the errors the memory is known to give into the ones that are said.
func said(err error) error {
	var already *memory.AlreadyRuleError
	switch {
	case errors.As(err, &already):
		return words.NewFault("memory.already_rule", "learning", already.Learning, "rule", already.Rule)
	case errors.Is(err, memory.ErrNotFound):
		return words.NewFault("memory.not_found")
	}
	return err
}

// visible drops the control and format characters but line breaks and tabs: a
// screen does not show them, nor what some of them hide.
func visible(r rune) rune {
	if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
		return -1
	}
	return r
}

// fit leaves of a text what is seen of it, trimmed, and rejects it when it is
// empty or longer than max letters.
func fit(text string, max int) (string, error) {
	text = strings.TrimSpace(strings.Map(visible, text))
	switch {
	case text == "":
		return "", words.NewFault("memory.empty")
	case utf8.RuneCountInString(text) > max:
		return "", words.NewFault("memory.long", "max", max)
	}
	return text, nil
}

// Learn saves something learnt in the repo.
func (m Memory) Learn(ctx context.Context, text string, files []string) (memory.Learning, error) {
	var out memory.Learning
	text, err := fit(text, maxLearning)
	if err != nil {
		return out, err
	}
	err = m.with(ctx, func(s Store) error {
		out, err = s.AddLearning(ctx, memory.Learning{Repo: m.Repo, Text: text, Files: files})
		return err
	})
	return out, err
}

// Draft is a rule and its question as Rule would save them, or why it would
// not: what the person is asked about is what is kept.
func (m Memory) Draft(text, question string) (string, string, error) {
	text, err := fit(text, maxRule)
	if err != nil {
		return "", "", err
	}
	question, err = fit(question, maxRule)
	if err != nil {
		return "", "", err
	}
	return text, question, nil
}

// Rule saves a rule of the repo, with the question it settles. Whoever calls
// it has already asked the person.
func (m Memory) Rule(ctx context.Context, text, question string) (memory.Rule, error) {
	var out memory.Rule
	text, question, err := m.Draft(text, question)
	if err != nil {
		return out, err
	}
	err = m.with(ctx, func(s Store) error {
		out, err = s.AddRule(ctx, memory.Rule{Repo: m.Repo, Text: text, Question: question, Origin: memory.OriginChat})
		return err
	})
	return out, err
}

// Recall searches the memory of the repo and the global one.
func (m Memory) Recall(ctx context.Context, query string) ([]memory.Hit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, words.NewFault("memory.empty")
	}
	var out []memory.Hit
	err := m.with(ctx, func(s Store) (err error) {
		out, err = s.Search(ctx, m.Repo, false, query, memory.SearchLimit)
		return err
	})
	return out, err
}

// List gives the rules and learnings of the repo and the global ones.
func (m Memory) List(ctx context.Context) (Listing, error) {
	var out Listing
	err := m.with(ctx, func(s Store) (err error) {
		out, err = m.list(ctx, s)
		return err
	})
	return out, err
}

func (m Memory) list(ctx context.Context, s Store) (Listing, error) {
	var l Listing
	var err error
	if l.Rules, err = s.Rules(ctx, m.Repo); err != nil {
		return Listing{}, err
	}
	if l.GlobalRules, err = s.GlobalRules(ctx); err != nil {
		return Listing{}, err
	}
	if l.GlobalLearnings, err = s.Learnings(ctx, memory.GlobalRepo); err != nil {
		return Listing{}, err
	}
	if l.Learnings, err = s.Learnings(ctx, m.Repo); err != nil {
		return Listing{}, err
	}
	return l, nil
}

// Delete removes a rule or a learning (K3, A7 or its id) and returns its alias.
func (m Memory) Delete(ctx context.Context, ref string) (string, error) {
	var out string
	err := m.with(ctx, func(s Store) (err error) {
		out, err = s.DeleteMemory(ctx, ref)
		return err
	})
	return out, err
}
