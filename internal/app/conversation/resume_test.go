package conversation

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

// Open does what the store does: it closes, on disk, what was left open.
func (s *fakeStore) Open(string, string) (Log, session.Replayed, error) {
	if s.fail != nil {
		return nil, session.Replayed{}, s.fail
	}
	s.log.mu.Lock()
	r, err := session.Replay(s.log.data)
	s.log.last, s.log.closed = r.Last, false
	s.log.mu.Unlock()
	if err != nil {
		return nil, session.Replayed{}, err
	}
	for _, e := range session.Closing(r.Chat, "cortada") {
		rec, err := s.log.Append(e)
		if err != nil {
			return nil, session.Replayed{}, err
		}
		r.Chat.Apply(e)
		r.Last, r.Records = rec.N, append(r.Records, rec)
	}
	return s.log, r, nil
}

// saved is a store with a session of those events, written and released.
func saved(t *testing.T, events ...chat.Event) *fakeStore {
	t.Helper()
	engine, store := newEngine(), &fakeStore{log: &fakeLog{}}
	l, err := Start(Config{Store: store, Header: header(),
		Launch: func(Options) (Engine, error) { return engine, nil }})
	if err != nil {
		t.Fatal(err)
	}
	engine.emit(events...)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return store
}

var (
	hello   = chat.Event{Type: chat.User, Text: "hola"}
	engine  = chat.Event{Type: chat.Session, Session: "/pi/uno"}
	ended   = chat.Event{Type: chat.TurnEnded, Result: chat.Done}
	withAll = []chat.Event{
		{Type: chat.Model, Model: "m"}, {Type: chat.Effort, Effort: "high"}, engine,
		turn, hello, text("buenas"), ended,
	}
)

// launcher records what each engine was launched with.
type launcher struct {
	engine *fakeEngine
	got    []Options
	fail   error
}

func (n *launcher) config(store Store) Config {
	return Config{Store: store, Header: header(), Launch: func(o Options) (Engine, error) {
		n.got = append(n.got, o)
		if n.fail != nil {
			return nil, n.fail
		}
		n.engine = newEngine()
		return n.engine, nil
	}}
}

func TestResume(t *testing.T) {
	t.Run("goes on in the same session with the numbers running", func(t *testing.T) {
		store, n := saved(t, withAll...), &launcher{}
		before := store.log.replay(t)
		l, err := Resume(n.config(store))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if want := (Options{Dir: "/p", Model: "m", Effort: "high", Session: "/pi/uno"}); len(n.got) != 1 || !reflect.DeepEqual(n.got[0], want) {
			t.Fatalf("launched with %+v", n.got)
		}
		if c, last := l.Snapshot(); last != before.Last || len(c.Items) != 2 {
			t.Fatalf("last %d, want %d; %+v", last, before.Last, c.Items)
		}
		ch := l.Follow(t.Context(), 0)
		for want := 1; want <= before.Last; want++ {
			if r, _ := next(t, ch); r.N != want {
				t.Fatalf("got %d, want %d", r.N, want)
			}
		}
		n.engine.emit(chat.Event{Type: chat.Notice, Text: "n"})
		if r, _ := next(t, ch); r.N != before.Last+1 || r.Event.Text != "n" {
			t.Fatalf("got %d %+v", r.N, r.Event)
		}
		if got := store.log.replay(t); got.Last != before.Last+1 || got.Skipped != 0 || len(store.created) != 1 {
			t.Fatalf("saved %+v", got)
		}
	})

	t.Run("gives the engine only the messages of the person, in order", func(t *testing.T) {
		mine := func(text, written string) chat.Event { return chat.Event{Type: chat.User, Text: text, Person: written} }
		store, n := saved(t, engine, turn, mine("uno", "uno"), mine("de una extensión", ""),
			mine("texto de la plantilla", "/plantilla"), hello, ended), &launcher{}
		l, err := Resume(n.config(store))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if got, want := n.got[0].Said, []chat.Said{{Text: "uno"}, {Text: "/plantilla"}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("said = %+v, want %+v", got, want)
		}
	})

	t.Run("gives the engine the answers and the noes of the person", func(t *testing.T) {
		no, yes := false, true
		ask := func(id string, q chat.Ask, a chat.Answer) []chat.Event {
			return []chat.Event{{Type: chat.Question, ID: id, Question: &q}, {Type: chat.Answered, ID: id, Answer: &a}}
		}
		push := chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "git push"}
		events := slices.Concat([]chat.Event{engine, turn},
			ask("a", push, chat.Answer{Confirmed: &no, Value: "todavía no"}),
			ask("b", push, chat.Answer{Confirmed: &yes}),
			ask("c", push, chat.Answer{Cancelled: true}),
			ask("d", chat.Ask{Kind: chat.AskSelect, Title: "¿Qué cola?", Own: true}, chat.Answer{Value: "en disco"}),
			ask("e", chat.Ask{Kind: chat.AskSelect, Title: "de una extensión"}, chat.Answer{Value: "x"}),
			[]chat.Event{hello, ended})
		store, n := saved(t, events...), &launcher{}
		l, err := Resume(n.config(store))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		want := []chat.Said{{Text: "todavía no", About: "bash git push", Refused: true}, {Text: "en disco", About: "¿Qué cola?"}}
		if got := n.got[0].Said; !reflect.DeepEqual(got, want) {
			t.Fatalf("said = %+v, want %+v", got, want)
		}
	})

	t.Run("what is given wins over what was saved", func(t *testing.T) {
		store, n := saved(t, withAll...), &launcher{}
		c := n.config(store)
		c.Model, c.Effort = "otro", "low"
		l, err := Resume(c)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if got := n.got[0]; got.Model != "otro" || got.Effort != "low" {
			t.Fatalf("launched with %+v", got)
		}
	})

	t.Run("a cut turn is closed as new records", func(t *testing.T) {
		store, n := saved(t, engine, turn, hello, text("a medias")), &launcher{}
		before := store.log.replay(t)
		l, err := Resume(n.config(store))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		c, last := l.Snapshot()
		if c.Turn.Running || c.Turn.Result != chat.Failed || last != before.Last+1 {
			t.Fatalf("last %d turn %+v", last, c.Turn)
		}
		ch := l.Follow(t.Context(), before.Last)
		if r, _ := next(t, ch); r.N != last || r.Event.Type != chat.TurnEnded {
			t.Fatalf("got %d %+v", r.N, r.Event)
		}
	})

	t.Run("an engine that cannot resume leaves the session free and readable", func(t *testing.T) {
		gone := errors.New("gone")
		store, n := saved(t, withAll...), &launcher{fail: gone}
		before := store.log.replay(t)
		if _, err := Resume(n.config(store)); !errors.Is(err, gone) {
			t.Fatalf("err = %v", err)
		}
		if got := store.log.replay(t); !store.log.closed || got.Last != before.Last || len(got.Chat.Items) != 2 {
			t.Fatalf("closed=%v %+v", store.log.closed, got)
		}
	})

	t.Run("of another engine", func(t *testing.T) {
		store, n := saved(t, withAll...), &launcher{}
		c := n.config(store)
		c.Header.Engine = "otro"
		if _, err := Resume(c); !errors.Is(err, ErrOtherEngine) {
			t.Fatalf("err = %v", err)
		}
		if len(n.got) != 0 || !store.log.closed {
			t.Fatalf("launched %+v, closed=%v", n.got, store.log.closed)
		}
	})

	t.Run("messages and nothing to go on by", func(t *testing.T) {
		store, n := saved(t, turn, hello, ended), &launcher{}
		if _, err := Resume(n.config(store)); !errors.Is(err, ErrNoResume) {
			t.Fatalf("err = %v", err)
		}
		if len(n.got) != 0 || !store.log.closed {
			t.Fatalf("launched %+v, closed=%v", n.got, store.log.closed)
		}
	})

	t.Run("a session that is busy", func(t *testing.T) {
		busy := errors.New("busy")
		n := &launcher{}
		if _, err := Resume(n.config(&fakeStore{fail: busy})); !errors.Is(err, busy) || len(n.got) != 0 {
			t.Fatalf("err = %v, launched %+v", err, n.got)
		}
	})

	t.Run("without messages it starts from nothing", func(t *testing.T) {
		store, n := saved(t, engine), &launcher{}
		l, err := Resume(n.config(store))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if n.got[0].Session != "" {
			t.Fatalf("launched with %+v", n.got[0])
		}
	})
}

// TestBriefKept: the starting text is saved with the chat, resuming it within an
// hour repeats it, and later, or without one saved, a new one is made.
func TestBriefKept(t *testing.T) {
	// start is a chat that began with the text "uno" and then had those events.
	start := func(t *testing.T, events ...chat.Event) *fakeStore {
		t.Helper()
		store, n := &fakeStore{log: &fakeLog{}}, &launcher{}
		c := n.config(store)
		c.Brief = func() string { return "uno" }
		l, err := Start(c)
		if err != nil {
			t.Fatal(err)
		}
		n.engine.emit(events...)
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if n.got[0].Brief != "uno" {
			t.Fatalf("launched with %+v", n.got[0])
		}
		return store
	}
	// resume goes on with it that long after its record number last, with a
	// memory that would now give "dos".
	resume := func(t *testing.T, store *fakeStore, last int, after time.Duration) (string, chat.Chat, int) {
		t.Helper()
		n := &launcher{}
		c := n.config(store)
		c.Brief = func() string { return "dos" }
		c.Now = func() time.Time { return clock(last).Add(after) }
		l, err := Resume(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		said, _ := l.Snapshot()
		briefed := 0
		for _, r := range store.log.replay(t).Records {
			if r.Event != nil && r.Event.Type == chat.Briefed {
				briefed++
			}
		}
		return n.got[0].Brief, said, briefed
	}
	talk := []chat.Event{engine, turn, hello, text("buenas"), ended}

	t.Run("a new chat saves it and shows nothing of it", func(t *testing.T) {
		got := start(t).log.replay(t)
		if got.Chat.Brief != "uno" || len(got.Chat.Items) != 0 || len(got.Records) != 1 {
			t.Fatalf("saved %+v", got)
		}
	})

	t.Run("within an hour it is repeated", func(t *testing.T) {
		store := start(t, talk...)
		used, said, briefed := resume(t, store, store.log.replay(t).Last, time.Hour-time.Second)
		if used != "uno" || said.Brief != "uno" || briefed != 1 {
			t.Fatalf("used %q, saved %q in %d records", used, said.Brief, briefed)
		}
	})

	t.Run("later it is made anew, and that one is repeated", func(t *testing.T) {
		store := start(t, talk...)
		used, said, briefed := resume(t, store, store.log.replay(t).Last, time.Hour+time.Second)
		if used != "dos" || said.Brief != "dos" || briefed != 2 || len(said.Items) != 2 {
			t.Fatalf("used %q, saved %q in %d records, %+v", used, said.Brief, briefed, said.Items)
		}
		// opening a chat does not move it in the list
		var listed session.Summary
		records := store.log.replay(t).Records
		for _, r := range records {
			listed.Add(r)
		}
		if at := records[len(records)-2].At; !listed.Updated.Equal(at) {
			t.Fatalf("updated %v, want %v", listed.Updated, at)
		}
		used, _, briefed = resume(t, store, store.log.replay(t).Last, time.Minute)
		if used != "dos" || briefed != 2 {
			t.Fatalf("then used %q, %d records", used, briefed)
		}
	})

	t.Run("what closes a cut turn is not use of the chat", func(t *testing.T) {
		store := start(t, engine, turn, hello, text("a medias"))
		last := store.log.replay(t).Last
		// the record that closes the turn is a second after the last one
		if used, _, _ := resume(t, store, last, time.Hour+500*time.Millisecond); used != "dos" {
			t.Fatalf("used %q", used)
		}
	})

	t.Run("opening it without sending anything is not use of the chat", func(t *testing.T) {
		store := start(t, talk...)
		last := store.log.replay(t).Last
		n := &launcher{}
		c := n.config(store)
		c.Brief = func() string { return "dos" }
		c.Now = func() time.Time { return clock(last).Add(50 * time.Minute) }
		l, err := Resume(c)
		if err != nil {
			t.Fatal(err)
		}
		n.engine.emit(chat.Event{Type: chat.Model, Model: "m"}, chat.Event{Type: chat.Effort, Effort: "high"},
			engine, chat.Event{Type: chat.Context, Context: &chat.ContextUse{}})
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if n.got[0].Brief != "uno" || store.log.replay(t).Last == last {
			t.Fatalf("launched with %+v", n.got[0])
		}
		// more than an hour after the turn, less than one after what opening wrote
		if used, _, _ := resume(t, store, last, time.Hour+500*time.Millisecond); used != "dos" {
			t.Fatalf("used %q", used)
		}
	})

	t.Run("a chat without one gets it", func(t *testing.T) {
		store := saved(t, withAll...)
		used, said, briefed := resume(t, store, store.log.replay(t).Last, time.Minute)
		if used != "dos" || said.Brief != "dos" || briefed != 1 {
			t.Fatalf("used %q, saved %q in %d records", used, said.Brief, briefed)
		}
	})
}

// TestTasks: the list is saved with the chat and comes back with it.
func TestTasks(t *testing.T) {
	list := []chat.Task{{Text: "a", State: chat.TaskDone}, {Text: "b", State: chat.TaskActive}}
	store, n := &fakeStore{log: &fakeLog{}}, &launcher{}
	l, err := Start(n.config(store))
	if err != nil {
		t.Fatal(err)
	}
	n.engine.emit(engine, turn, hello, chat.Event{Type: chat.Tasks, Tasks: list}, ended)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	again := &launcher{}
	l, err = Resume(again.config(store))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Snapshot(); !reflect.DeepEqual(got.Tasks, list) {
		t.Errorf("tasks = %+v", got.Tasks)
	}
}
