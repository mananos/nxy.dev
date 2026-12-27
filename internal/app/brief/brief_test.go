package brief

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

var ctx = context.Background()

type fake struct {
	rules, global []memory.Rule
	learnings     map[string][]memory.Learning
	hits          []memory.Hit
	err           error

	added     []memory.Learning
	addedRule []memory.Rule
	counted   []string
	query     string
	deleted   string
	closed    int
}

func (f *fake) Rules(_ context.Context, repo string) ([]memory.Rule, error) {
	if repo != "repo" {
		return nil, errors.New("other repo " + repo)
	}
	return slices.Clone(f.rules), f.err
}

func (f *fake) GlobalRules(context.Context) ([]memory.Rule, error) {
	return slices.Clone(f.global), f.err
}

func (f *fake) Learnings(_ context.Context, repo string) ([]memory.Learning, error) {
	return slices.Clone(f.learnings[repo]), f.err
}

func (f *fake) CountDeliveries(_ context.Context, ids []string) error {
	f.counted = append(f.counted, ids...)
	return nil
}

func (f *fake) AddLearning(_ context.Context, l memory.Learning) (memory.Learning, error) {
	f.added = append(f.added, l)
	return l, f.err
}

func (f *fake) AddRule(_ context.Context, r memory.Rule) (memory.Rule, error) {
	f.addedRule = append(f.addedRule, r)
	return r, f.err
}

func (f *fake) Search(_ context.Context, repo string, all bool, q string, _ int) ([]memory.Hit, error) {
	f.query = fmt.Sprint(repo, " ", all, " ", q)
	return f.hits, f.err
}

func (f *fake) DeleteMemory(_ context.Context, ref string) (string, error) {
	f.deleted = ref
	return ref, f.err
}

func (f *fake) Close() error {
	f.closed++
	return nil
}

func over(f *fake) Memory {
	return Memory{Repo: "repo", Open: func(context.Context) (Store, error) { return f, nil }}
}

func rule(n int, short, text string) memory.Rule {
	return memory.Rule{Meta: memory.Meta{ID: "id" + short, CreatedAt: int64(n)}, Short: short, Text: text}
}

func learning(short, text string, seen int) memory.Learning {
	return memory.Learning{Meta: memory.Meta{ID: "id" + short}, Short: short, Text: text, Seen: seen}
}

func text(t *testing.T, m Memory) string {
	t.Helper()
	s, err := m.Text(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// inOrder fails unless every part is in s, each after the one before.
func inOrder(t *testing.T, s string, parts ...string) {
	t.Helper()
	rest := s
	for _, p := range parts {
		_, after, found := strings.Cut(rest, p)
		if !found {
			t.Fatalf("%q is missing or out of place in:\n%s", p, s)
		}
		rest = after
	}
}

func TestBrief(t *testing.T) {
	t.Run("instructions", func(t *testing.T) {
		s := Instructions()
		if len(s) == 0 || len(s) > 1500 {
			t.Errorf("%d bytes, the cap is 1500", len(s))
		}
		for _, want := range []string{"nxy_learn", "nxy_rule", "nxy_recall", "nxy_ask", "nxy_tasks", "language"} {
			if !strings.Contains(s, want) {
				t.Errorf("they do not say %q", want)
			}
		}
	})

	t.Run("without memory", func(t *testing.T) {
		// without memory no tool of it is named
		alone := text(t, Memory{})
		if alone != withoutMemory() || !strings.Contains(alone, "no memory") || !strings.Contains(alone, "nxy_ask") || !strings.Contains(alone, "nxy_tasks") || len(alone) > 1500 {
			t.Errorf("got %q", alone)
		}
		for _, tool := range []string{"nxy_learn", "nxy_rule", "nxy_recall"} {
			if strings.Contains(alone, tool) {
				t.Errorf("%s is named without memory", tool)
			}
		}
		if got := text(t, over(&fake{})); got != Instructions() {
			t.Errorf("empty memory: %q", got)
		}
		broken := Memory{Repo: "repo", Open: func(context.Context) (Store, error) { return nil, ErrNewer }}
		got, err := broken.Text(ctx)
		if got != withoutMemory() || !errors.Is(err, ErrNewer) {
			t.Errorf("got %q %v", got, err)
		}
		f := &fake{err: errors.New("disk")}
		got, err = over(f).Text(ctx)
		if got != Instructions() || err == nil || f.closed != 1 {
			t.Errorf("got %q %v, closed %d", got, err, f.closed)
		}
	})

	t.Run("what it carries, in a fixed order", func(t *testing.T) {
		planner := rule(3, "G2", "only for planners")
		planner.Roles = []string{memory.RolePlanner}
		f := &fake{
			rules:  []memory.Rule{rule(2, "K2", "second rule"), rule(1, "K1", "first\nrule\r\n\tin lines")},
			global: []memory.Rule{planner, rule(1, "G1", "always test")},
			learnings: map[string][]memory.Learning{
				"repo":            {learning("A1", "seen once", 1), learning("A2", "seen a lot", 5)},
				memory.GlobalRepo: {learning("A3", "of every project", 3)},
			},
		}
		got := text(t, over(f))
		if !strings.HasPrefix(got, Instructions()) {
			t.Error("the instructions do not go first")
		}
		inOrder(t, got, "K1: first rule in lines\n", "K2: second rule", "G1: always test", memory.GlobalPrecedence,
			"A2: seen a lot", "A3: of every project", "A1: seen once")
		if strings.Contains(got, "planners") || strings.Contains(got, "more entries") {
			t.Errorf("it carries too much:\n%s", got)
		}
		slices.Reverse(f.rules)
		slices.Reverse(f.learnings["repo"])
		f.counted = nil
		if again := text(t, over(f)); again != got {
			t.Errorf("the order changed:\n%s", again)
		}
		if want := []string{"idK1", "idK2", "idG1"}; !slices.Equal(f.counted, want) {
			t.Errorf("deliveries %v, want %v", f.counted, want)
		}
		if f.closed != 2 {
			t.Errorf("closed %d times", f.closed)
		}
	})

	t.Run("a huge memory", func(t *testing.T) {
		f := &fake{learnings: map[string][]memory.Learning{}}
		for i := range 40 {
			f.rules = append(f.rules, rule(i, fmt.Sprintf("K%d", i+1), strings.Repeat("r", 200)))
		}
		for i := range 500 {
			f.learnings["repo"] = append(f.learnings["repo"], learning(fmt.Sprintf("A%d", i+1), strings.Repeat("l", 200), 500-i))
		}
		got := text(t, over(f))
		if len(got) > 12000 || len(got) < 11000 {
			t.Errorf("%d bytes, the cap is 12000", len(got))
		}
		// the rules stay, the least seen learnings are cut
		inOrder(t, got, "K1: ", "K40: ", "A1: ", "A2: ")
		if strings.Contains(got, "A500:") {
			t.Error("the least seen is in")
		}
		lines := 0
		for _, l := range strings.Split(got, "\n") {
			if strings.HasPrefix(l, "A") && strings.Contains(l, ": l") {
				lines++
			}
		}
		if want := fmt.Sprintf("%d more", 500-lines); !strings.Contains(got, want) {
			t.Errorf("it does not count what is left out (%s):\n%s", want, got[len(got)-200:])
		}

		// with more rules than fit, no learning takes their place
		for i := 40; i < 200; i++ {
			f.rules = append(f.rules, rule(i, fmt.Sprintf("K%d", i+1), strings.Repeat("r", 200)))
		}
		f.global = []memory.Rule{rule(1, "G1", "short")}
		f.counted = nil
		got = text(t, over(f))
		if len(got) > 12000 || strings.Contains(got, "A1: ") || strings.Contains(got, "G1: ") || !strings.Contains(got, "K1: ") {
			t.Errorf("%d bytes:\n%s", len(got), got[len(got)-300:])
		}
		if len(f.counted) == 0 || len(f.counted) >= 200 {
			t.Errorf("%d deliveries", len(f.counted))
		}
	})

	t.Run("learn and rule", func(t *testing.T) {
		f := &fake{}
		m := over(f)
		if _, err := m.Learn(ctx, "  Tests need TZ.  ", []string{"a.go"}); err != nil {
			t.Fatal(err)
		}
		if l := f.added[0]; l.Repo != "repo" || l.Text != "Tests need TZ." || !slices.Equal(l.Files, []string{"a.go"}) {
			t.Errorf("%+v", l)
		}
		if _, err := m.Rule(ctx, " Always test. ", " when? "); err != nil {
			t.Fatal(err)
		}
		if r := f.addedRule[0]; r.Repo != "repo" || r.Text != "Always test." || r.Question != "when?" || r.Origin != memory.OriginChat {
			t.Errorf("%+v", r)
		}
		// the caps count letters, not bytes
		if _, err := m.Learn(ctx, strings.Repeat("ñ", 300), nil); err != nil {
			t.Error(err)
		}
		if _, err := m.Rule(ctx, strings.Repeat("ñ", 500), "q"); err != nil {
			t.Error(err)
		}
		long, empty := words.NewFault("memory.long"), words.NewFault("memory.empty")
		_, e1 := m.Learn(ctx, strings.Repeat("a", 301), nil)
		_, e2 := m.Rule(ctx, strings.Repeat("a", 501), "q")
		_, e3 := m.Rule(ctx, "a", strings.Repeat("a", 501))
		_, e4 := m.Learn(ctx, " \n ", nil)
		_, e5 := m.Rule(ctx, "", "q")
		_, e6 := m.Rule(ctx, "a", " ")
		for i, c := range []struct{ got, want error }{{e1, long}, {e2, long}, {e3, long}, {e4, empty}, {e5, empty}, {e6, empty}} {
			if !errors.Is(c.got, c.want) {
				t.Errorf("%d: %v, want %v", i+1, c.got, c.want)
			}
		}
		if len(f.added) != 2 || len(f.addedRule) != 2 {
			t.Errorf("rejected ones were saved: %d %d", len(f.added), len(f.addedRule))
		}
	})

	t.Run("what is not seen is not saved", func(t *testing.T) {
		f := &fake{}
		m := over(f)
		const hidden, seen = "Usar\ttabs\u001b]y\nmas\u0007\u200b\u202e\U000e0041\r\u009b", "Usar\ttabs]y\nmas"
		draft, question, err := m.Draft(hidden, hidden)
		if err != nil || draft != seen || question != seen {
			t.Errorf("draft %q %q %v", draft, question, err)
		}
		if _, err := m.Rule(ctx, hidden, hidden); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Learn(ctx, hidden, nil); err != nil {
			t.Fatal(err)
		}
		if r, l := f.addedRule[0], f.added[0]; r.Text != seen || r.Question != seen || l.Text != seen {
			t.Errorf("saved %q %q %q", r.Text, r.Question, l.Text)
		}
		if _, err := m.Learn(ctx, "\u200b\u0007", nil); !errors.Is(err, words.NewFault("memory.empty")) {
			t.Error(err)
		}
	})

	t.Run("recall, list and delete", func(t *testing.T) {
		f := &fake{
			hits:   []memory.Hit{{Short: "A1"}},
			rules:  []memory.Rule{rule(1, "K1", "a")},
			global: []memory.Rule{rule(1, "G1", "b")},
			learnings: map[string][]memory.Learning{
				"repo":            {learning("A1", "c", 1)},
				memory.GlobalRepo: {learning("A2", "d", 1)},
			},
		}
		m := over(f)
		if hits, err := m.Recall(ctx, " TZ "); err != nil || len(hits) != 1 || f.query != "repo false TZ" {
			t.Error(hits, err, f.query)
		}
		if _, err := m.Recall(ctx, " "); !errors.Is(err, words.NewFault("memory.empty")) {
			t.Error(err)
		}
		l, err := m.List(ctx)
		if err != nil || len(l.Rules) != 1 || len(l.GlobalRules) != 1 || len(l.GlobalLearnings) != 1 || len(l.Learnings) != 1 ||
			l.Rules[0].Short != "K1" || l.GlobalRules[0].Short != "G1" || l.Learnings[0].Short != "A1" || l.GlobalLearnings[0].Short != "A2" {
			t.Errorf("%+v %v", l, err)
		}
		if len(f.counted) != 0 {
			t.Error("listing counts deliveries")
		}
		if short, err := m.Delete(ctx, "A1"); err != nil || short != "A1" || f.deleted != "A1" {
			t.Error(short, err)
		}
		if f.closed != 3 {
			t.Errorf("closed %d times, once per operation", f.closed)
		}
	})

	t.Run("known errors are said", func(t *testing.T) {
		for _, lang := range []string{"es", "en"} {
			w := words.New(lang)
			for _, c := range []struct {
				err  error
				key  string
				want string
			}{
				{memory.ErrNotFound, "memory.not_found", ""},
				{fmt.Errorf("x: %w", &memory.AlreadyRuleError{Learning: "A1", Rule: "K3"}), "memory.already_rule", "K3"},
			} {
				_, err := over(&fake{err: c.err}).Learn(ctx, "a", nil)
				if said := w.Error(err); !errors.Is(err, words.NewFault(c.key)) || said == c.key || !strings.Contains(said, c.want) {
					t.Errorf("%s: %v said %q", lang, err, said)
				}
				if _, err := over(&fake{err: c.err}).Delete(ctx, "A1"); !errors.Is(err, words.NewFault(c.key)) {
					t.Error(err)
				}
			}
			for _, e := range []error{ErrNewer, ErrOlder} {
				if said := w.Error(e); said == e.Error() {
					t.Errorf("%s: %v is not said", lang, e)
				}
			}
			if said := w.Error(words.NewFault("memory.long", "max", 300)); !strings.Contains(said, "300") {
				t.Errorf("%s: %q", lang, said)
			}
		}
		_, err := Memory{}.Learn(ctx, "a", nil)
		if !errors.Is(err, ErrNone) {
			t.Error(err)
		}
	})
}
