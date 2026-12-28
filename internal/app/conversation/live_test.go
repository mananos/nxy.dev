package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

type fakeEngine struct {
	events chan chat.Event
	stops  chan struct{}
	sent   []string
	later  []string // given to SendLater
	images []chat.Image
	once   sync.Once
}

func (e *fakeEngine) SendLater(text string, images ...chat.Image) error {
	e.images = append(e.images, images...)
	e.later = append(e.later, text)
	return nil
}

func newEngine() *fakeEngine {
	return &fakeEngine{events: make(chan chat.Event), stops: make(chan struct{}, 8)}
}

func (e *fakeEngine) Events() <-chan chat.Event { return e.events }
func (e *fakeEngine) Send(text string, images ...chat.Image) error {
	e.sent, e.images = append(e.sent, text), append(e.images, images...)
	return nil
}
func (e *fakeEngine) Stop() chat.Pending { e.stops <- struct{}{}; return chat.Pending{} }
func (e *fakeEngine) Withdraw(text string, later bool) (bool, error) {
	e.sent = append(e.sent, fmt.Sprintf("withdraw %s %t", text, later))
	return true, nil
}
func (e *fakeEngine) Answer(string, chat.Answer) error      { return nil }
func (e *fakeEngine) Models() ([]chat.ModelInfo, error)     { return nil, nil }
func (e *fakeEngine) SetModel(string, string) error         { return nil }
func (e *fakeEngine) SetMode(chat.Mode) error               { return nil }
func (e *fakeEngine) Efforts() ([]string, error)            { return nil, nil }
func (e *fakeEngine) Commands() ([]chat.CommandInfo, error) { return nil, nil }
func (e *fakeEngine) SetEffort(string) error                { return nil }
func (e *fakeEngine) Restart() error                        { return nil }
func (e *fakeEngine) Compact(notes string) error {
	e.sent = append(e.sent, "compact "+notes)
	return nil
}
func (e *fakeEngine) Providers(refresh string) ([]chat.Provider, error) {
	return []chat.Provider{{ID: refresh}}, nil
}
func (e *fakeEngine) Close() error { e.once.Do(func() { close(e.events) }); return nil }
func (e *fakeEngine) emit(events ...chat.Event) {
	for _, ev := range events {
		e.events <- ev
	}
}

// fakeLog keeps in memory the bytes the file of a session would have.
type fakeLog struct {
	mu     sync.Mutex
	data   []byte
	last   int
	fail   error
	closed bool
}

// clock gives each record a time, a second after the one before.
func clock(n int) time.Time { return time.Date(2026, 1, 2, 3, 0, n, 0, time.UTC) }

func (l *fakeLog) Append(e chat.Event) (session.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail != nil {
		return session.Record{}, l.fail
	}
	l.last++
	r := session.Record{N: l.last, At: clock(l.last), Event: &e}
	line, err := r.Line()
	if err != nil {
		return session.Record{}, err
	}
	l.data = append(l.data, line...)
	return r, nil
}

func (l *fakeLog) Rename(title string) (session.Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail != nil {
		return session.Record{}, l.fail
	}
	l.last++
	r := session.Record{N: l.last, At: clock(l.last), Title: &title}
	line, err := r.Line()
	if err != nil {
		return session.Record{}, err
	}
	l.data = append(l.data, line...)
	return r, nil
}

func (l *fakeLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}

func (l *fakeLog) breakWith(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail = err
}

func (l *fakeLog) replay(t *testing.T) session.Replayed {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	r, err := session.Replay(l.data)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type fakeStore struct {
	log     *fakeLog
	created []session.Header
	fail    error
}

func (s *fakeStore) Create(h session.Header) (Log, error) {
	if s.fail != nil {
		return nil, s.fail
	}
	h.Version = session.Version
	line, err := h.Line()
	if err != nil {
		return nil, err
	}
	s.created = append(s.created, h)
	s.log.data = line
	return s.log, nil
}

func header() session.Header { return session.Header{ID: "s1", Dir: "/p", Engine: "fake"} }

func start(t *testing.T) (*Live, *fakeEngine, *fakeLog) {
	t.Helper()
	engine, log := newEngine(), &fakeLog{}
	l, err := Start(Config{
		Store:  &fakeStore{log: log},
		Launch: func(Options) (Engine, error) { return engine, nil },
		Header: header(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, engine, log
}

func next(t *testing.T, ch <-chan session.Record) (session.Record, bool) {
	t.Helper()
	select {
	case r, ok := <-ch:
		return r, ok
	case <-time.After(time.Second):
		t.Fatal("nothing in a second")
		return session.Record{}, false
	}
}

func text(delta string) chat.Event { return chat.Event{Type: chat.Text, ID: "b", Delta: delta} }

var turn = chat.Event{Type: chat.TurnStarted}

func TestImages(t *testing.T) {
	l, engine, log := start(t)
	ch := l.Follow(t.Context(), 0)
	picture := chat.Picture{Name: "captura.png", Width: 800, Height: 600}
	image := chat.Image{Picture: picture, Type: "image/png", Data: []byte("los datos")}
	other := chat.Image{Picture: chat.Picture{Width: 2, Height: 3}, Type: "image/jpeg", Data: []byte("otros")}
	if err := l.Send("[imagen 1] [imagen 2]", image, other); err != nil {
		t.Fatal(err)
	}
	if err := l.SendLater("[imagen 1]", other); err != nil {
		t.Fatal(err)
	}
	if want := []chat.Image{image, other, other}; !reflect.DeepEqual(engine.images, want) {
		t.Fatalf("images = %+v", engine.images)
	}
	engine.emit(chat.Event{Type: chat.User, Text: "[imagen 1] [imagen 2]", Images: []chat.Picture{picture, other.Picture}})
	next(t, ch)
	want := []chat.Picture{picture, other.Picture}
	if c, _ := l.Snapshot(); len(c.Items) != 1 || !reflect.DeepEqual(c.Items[0].Images, want) {
		t.Fatalf("items = %+v", c.Items)
	}
	if saved := log.replay(t).Chat; len(saved.Items) != 1 || !reflect.DeepEqual(saved.Items[0].Images, want) {
		t.Fatalf("resumed = %+v", saved.Items)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	line := string(log.data)
	for _, has := range []string{`"captura.png"`, `"width":800`, `"height":600`} {
		if !strings.Contains(line, has) {
			t.Errorf("%s is not saved: %s", has, line)
		}
	}
	// the data would go in base64
	if strings.Contains(line, "bG9zIGRhdG9z") || strings.Contains(line, "image/png") {
		t.Errorf("the data are saved: %s", line)
	}
}

func TestSendLater(t *testing.T) {
	l, engine, log := start(t)
	ch := l.Follow(t.Context(), 0)
	if err := l.SendLater("después"); err != nil || !reflect.DeepEqual(engine.later, []string{"después"}) || engine.sent != nil {
		t.Fatalf("later %q, sent %q, %v", engine.later, engine.sent, err)
	}
	log.breakWith(errors.New("disco lleno"))
	engine.emit(chat.Event{Type: chat.User, Text: "hola"})
	if r, ok := next(t, ch); ok {
		t.Fatalf("got %+v", r)
	}
	if err := l.SendLater("otro"); err == nil || len(engine.later) != 1 {
		t.Fatalf("later %q, %v", engine.later, err)
	}
}

func TestLive(t *testing.T) {
	t.Run("pending pieces are joined and written in time", func(t *testing.T) {
		l, engine, _ := start(t)
		ch := l.Follow(t.Context(), 0)
		engine.emit(turn, text("ho"), text("la"))
		next(t, ch)
		r, _ := next(t, ch) // nothing else comes: the time writes it
		if r.N != 2 || r.Event.Delta != "hola" {
			t.Fatalf("got %d %+v", r.N, r.Event)
		}
		engine.emit(text("!"), chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		if r, _ = next(t, ch); r.Event.Delta != "!" {
			t.Fatalf("pending goes before another event, got %+v", r.Event)
		}
		if r, _ = next(t, ch); r.Event.Type != chat.TurnEnded {
			t.Fatalf("got %+v", r.Event)
		}
	})

	t.Run("a queued message is withdrawn while the conversation is saved", func(t *testing.T) {
		l, engine, _ := start(t)
		if taken, err := l.Withdraw("uno", true); !taken || err != nil {
			t.Fatalf("withdraw %t, %v", taken, err)
		}
		if !slices.Equal(engine.sent, []string{"withdraw uno true"}) {
			t.Fatalf("sent %q", engine.sent)
		}
		l.fail(errors.New("disco lleno"))
		if _, err := l.Withdraw("dos", false); err == nil || len(engine.sent) != 1 {
			t.Fatalf("sent %q, %v", engine.sent, err)
		}
	})

	t.Run("a title is saved and followed, and is not activity", func(t *testing.T) {
		l, engine, log := start(t)
		ch := l.Follow(t.Context(), 0)
		engine.emit(chat.Event{Type: chat.User, Text: "hola"})
		next(t, ch)
		if err := l.Rename("Lo del login"); err != nil {
			t.Fatal(err)
		}
		r, _ := next(t, ch)
		if r.N != 2 || r.Title == nil || *r.Title != "Lo del login" {
			t.Fatalf("got %+v", r)
		}
		sum := session.NewSummary(header())
		for _, rec := range log.replay(t).Records {
			sum.Add(rec)
		}
		before := sum
		sum.Add(r)
		if sum.Title() != "Lo del login" || sum.Updated != before.Updated {
			t.Fatalf("summary %+v", sum)
		}
		if _, n := l.Snapshot(); n != 2 {
			t.Fatalf("last record %d", n)
		}
		log.breakWith(errors.New("disco lleno"))
		if err := l.Rename("otro"); err == nil {
			t.Fatal("not saved and not said")
		}
	})

	t.Run("the snapshot is the saved one", func(t *testing.T) {
		l, engine, log := start(t)
		ch := l.Follow(t.Context(), 0)
		engine.emit(
			chat.Event{Type: chat.User, Text: "hi"}, turn, text("a"), text("b"),
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "x", Input: json.RawMessage("{ \"a\": 1 }")},
			chat.Event{Type: chat.ToolOutput, ID: "t", Text: "one"},
			chat.Event{Type: chat.ToolOutput, ID: "t", Text: "one two"},
			chat.Event{Type: chat.ToolEnded, ID: "t", Text: "one two"},
			chat.Event{Type: chat.TurnEnded, Result: chat.Done},
		)
		for {
			if r, _ := next(t, ch); r.Event.Type == chat.TurnEnded {
				break
			}
		}
		got, n := l.Snapshot()
		saved := log.replay(t)
		if !reflect.DeepEqual(got, saved.Chat) || n != saved.Last {
			t.Fatalf("live %d %+v\nsaved %d %+v", n, got, saved.Last, saved.Chat)
		}
	})

	t.Run("a snapshot does not change afterwards", func(t *testing.T) {
		l, engine, _ := start(t)
		ch := l.Follow(t.Context(), 0)
		engine.emit(turn, text("a"))
		next(t, ch)
		next(t, ch)
		before, _ := l.Snapshot()
		engine.emit(text("b"))
		next(t, ch)
		if before.Items[0].Text != "a" {
			t.Fatalf("got %q", before.Items[0].Text)
		}
	})

	t.Run("close saves what waits and releases the session", func(t *testing.T) {
		l, engine, log := start(t)
		engine.emit(turn, text("last"))
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if r := log.replay(t); len(r.Chat.Items) != 1 || r.Chat.Items[0].Text != "last" || !log.closed {
			t.Fatalf("closed=%v %+v", log.closed, r.Chat)
		}
	})

	t.Run("a disk that fails stops the turn", func(t *testing.T) {
		l, engine, log := start(t)
		ch := l.Follow(t.Context(), 0)
		engine.emit(turn)
		next(t, ch)
		full := errors.New("disk full")
		log.breakWith(full)
		engine.emit(chat.Event{Type: chat.Notice, Text: "n"})
		select {
		case <-engine.stops:
		case <-time.After(time.Second):
			t.Fatal("the turn was not stopped")
		}
		log.breakWith(nil) // nothing is written after the gap
		engine.emit(chat.Event{Type: chat.Notice, Text: "m"})
		if err := l.Send("more"); !errors.Is(err, full) || len(engine.sent) != 0 {
			t.Fatalf("send=%v sent=%v", err, engine.sent)
		}
		if err := l.Answer("q", chat.Answer{}); !errors.Is(err, full) {
			t.Fatalf("answer=%v", err)
		}
		if err := l.Close(); !errors.Is(err, full) {
			t.Fatalf("close=%v", err)
		}
		if c, n := l.Snapshot(); n != 1 || len(c.Items) != 0 || log.replay(t).Last != 1 {
			t.Fatalf("n=%d %+v", n, c)
		}
	})

	t.Run("launch", func(t *testing.T) {
		engine, store := newEngine(), &fakeStore{log: &fakeLog{}}
		var got Options
		l, err := Start(Config{
			Store:  store,
			Launch: func(o Options) (Engine, error) { got = o; return engine, nil },
			Header: header(), Model: "m", Effort: "high",
		})
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if want := (Options{Dir: "/p", Model: "m", Effort: "high"}); !reflect.DeepEqual(got, want) || len(store.created) != 1 {
			t.Fatalf("options %+v, created %d", got, len(store.created))
		}
		if err := l.Send("hi"); err != nil || len(engine.sent) != 1 {
			t.Fatalf("send=%v %v", err, engine.sent)
		}
	})

	t.Run("a failed start leaves nothing", func(t *testing.T) {
		boom := errors.New("boom")
		store := &fakeStore{log: &fakeLog{}}
		_, err := Start(Config{Store: store, Header: header(),
			Launch: func(Options) (Engine, error) { return nil, boom }})
		if !errors.Is(err, boom) || len(store.created) != 0 {
			t.Fatalf("err=%v created=%d", err, len(store.created))
		}
		engine := newEngine()
		_, err = Start(Config{Store: &fakeStore{fail: boom}, Header: header(),
			Launch: func(Options) (Engine, error) { return engine, nil }})
		if _, open := <-engine.events; !errors.Is(err, boom) || open {
			t.Fatalf("err=%v open=%v", err, open)
		}
	})
}

func TestFollow(t *testing.T) {
	const total = 200
	notice := chat.Event{Type: chat.Notice, Text: "n"}

	t.Run("readers from different numbers while writing", func(t *testing.T) {
		l, engine, _ := start(t)
		slow := l.Follow(t.Context(), 0) // nobody reads it until the end
		var wg sync.WaitGroup
		read := func(from int, ch <-chan session.Record) {
			want := from + 1
			for r := range ch {
				if r.N != want {
					t.Errorf("from %d: got %d, want %d", from, r.N, want)
				}
				want = r.N + 1
			}
			if want != total+1 {
				t.Errorf("from %d: ended before %d", from, want)
			}
		}
		follow := func(from int) {
			ch := l.Follow(t.Context(), from)
			wg.Go(func() { read(from, ch) })
		}
		follow(0)
		for i := range total {
			if i%20 == 0 {
				_, n := l.Snapshot()
				follow(n)
				follow(i / 2)
			}
			select {
			case engine.events <- notice:
			case <-time.After(time.Second):
				t.Fatal("a slow reader holds the conversation back")
			}
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		read(0, slow)
		wg.Wait()
	})

	t.Run("a failed save ends it", func(t *testing.T) {
		l, engine, log := start(t)
		ch := l.Follow(t.Context(), 0)
		engine.emit(notice)
		next(t, ch)
		log.breakWith(errors.New("disk full"))
		engine.emit(notice)
		if r, open := next(t, ch); open {
			t.Fatalf("got %+v, want the end without closing the conversation", r)
		}
	})

	t.Run("cancel ends it", func(t *testing.T) {
		l, engine, _ := start(t)
		ctx, cancel := context.WithCancel(t.Context())
		idle, unread := l.Follow(ctx, 0), l.Follow(ctx, 0)
		engine.emit(notice)
		next(t, idle)
		cancel()
		if _, open := next(t, idle); open {
			t.Fatal("still open")
		}
		for open := true; open; {
			_, open = next(t, unread)
		}
	})
}

func TestLiveTitle(t *testing.T) {
	engine, log := newEngine(), &fakeLog{}
	store := &fakeStore{log: log}
	config := Config{Store: store, Header: header(), Launch: func(Options) (Engine, error) { return engine, nil }}
	l, err := Start(config)
	if err != nil {
		t.Fatal(err)
	}
	ch := l.Follow(t.Context(), 0)
	title := func(want string) {
		t.Helper()
		if got := l.Title(); got != want {
			t.Fatalf("title = %q, want %q", got, want)
		}
	}
	title("")
	engine.emit(
		chat.Event{Type: chat.User, Text: "arreglá\n  el login"}, turn,
		chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "bash"},
		chat.Event{Type: chat.ToolEnded, ID: "t"},
		chat.Event{Type: chat.Session, Session: "/pi/uno"},
		chat.Event{Type: chat.TurnEnded, Result: chat.Done},
	)
	for range 6 {
		next(t, ch)
	}
	title("arreglá el login")
	for _, c := range []struct{ name, want string }{{"Lo del login", "Lo del login"}, {"", "arreglá el login"}, {"A mano", "A mano"}} {
		if err := l.Rename(c.name); err != nil {
			t.Fatal(err)
		}
		next(t, ch)
		title(c.want)
	}

	live, _ := l.Snapshot()
	if it := live.Items[1]; it.Ended.Sub(it.Began) != time.Second || live.Turn.Ended.Sub(live.Turn.Began) != 4*time.Second {
		t.Fatalf("times: %+v %+v", it, live.Turn)
	}
	if got := log.replay(t).Chat; !reflect.DeepEqual(got, live) {
		t.Fatalf("live %+v\nread %+v", live, got)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	engine = newEngine()
	again, err := Resume(config)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got, _ := again.Snapshot(); !reflect.DeepEqual(got, live) || again.Title() != "A mano" {
		t.Fatalf("resumed %q %+v", again.Title(), got)
	}
}

func TestCompact(t *testing.T) {
	engine := newEngine()
	l := &Live{engine: engine}
	if err := l.Compact("los nombres"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(engine.sent, []string{"compact los nombres"}) {
		t.Errorf("sent = %q", engine.sent)
	}
	l.failed = errors.New("no se guarda")
	if err := l.Compact(""); err == nil || len(engine.sent) != 1 {
		t.Errorf("err = %v, sent = %q", err, engine.sent)
	}
}
