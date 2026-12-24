package conversation

import (
	"errors"
	"reflect"
	"testing"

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

	t.Run("tells the engine the notices the chat has", func(t *testing.T) {
		first := chat.Event{Type: chat.Notice, Level: "note", Text: "uno"}
		second := chat.Event{Type: chat.Notice, Level: "error", Text: "dos"}
		for name, events := range map[string][]chat.Event{
			"with messages":    {first, engine, turn, hello, ended, second},
			"without messages": {first, engine, second},
		} {
			store, n := saved(t, events...), &launcher{}
			l, err := Resume(n.config(store))
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			if got := n.got[0].Notices; !reflect.DeepEqual(got, []string{"uno", "dos"}) {
				t.Errorf("%s: notices = %q", name, got)
			}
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
