package pi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/app/conversation"
	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/store/sessions"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// disk is the real store behind the interface of the conversation.
type disk struct{ s *sessions.Store }

func (d disk) Create(h session.Header) (conversation.Log, error) {
	l, err := d.s.Create(h)
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (d disk) Open(dir, id string) (conversation.Log, session.Replayed, error) {
	l, r, err := d.s.Open(dir, id)
	if err != nil {
		return nil, r, err
	}
	return l, r, nil
}

// world is a folder with its saved sessions and a fake Pi.
type world struct {
	t     *testing.T
	store *sessions.Store
	dir   string
	log   string
	file  string // the session file of Pi
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t:     t,
		store: sessions.New(t.TempDir(), words.New("es")),
		dir:   t.TempDir(),
		log:   filepath.Join(t.TempDir(), "fake.jsonl"),
		file:  filepath.Join(t.TempDir(), "pi.jsonl"),
	}
	if err := os.WriteFile(w.file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) config() conversation.Config {
	return conversation.Config{
		Store:  disk{w.store},
		Header: session.Header{ID: "s1", Dir: w.dir, Engine: "pi"},
		Launch: func(o conversation.Options) (conversation.Engine, error) {
			s, err := Open(Options{
				Dir: o.Dir, Model: o.Model, Effort: o.Effort, Session: o.Session,
				Env:  []string{fakeVar + "=1", fakeLogVar + "=" + w.log, fakeSessionVar + "=" + w.file},
				argv: []string{os.Args[0]},
			})
			if err != nil {
				return nil, err
			}
			return s, nil
		},
	}
}

func (w *world) launches() [][]string { return (&client{t: w.t, log: w.log}).launches() }

func (w *world) read() session.Replayed {
	w.t.Helper()
	r, err := w.store.Read(w.dir, "s1")
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// sendTurn sends a message and waits for the end of its turn to be saved.
func sendTurn(t *testing.T, l *conversation.Live, text string) {
	t.Helper()
	_, n := l.Snapshot()
	ctx, cancel := context.WithTimeout(t.Context(), testWait)
	defer cancel()
	records := l.Follow(ctx, n)
	if err := l.Send(text); err != nil {
		t.Fatalf("Send(%q): %v", text, err)
	}
	for r := range records {
		if r.Event != nil && r.Event.Type == chat.TurnEnded {
			return
		}
	}
	t.Fatalf("no end of the turn of %q", text)
}

// talk starts a conversation, says the messages and closes it.
func (w *world) talk(messages ...string) {
	w.t.Helper()
	l, err := conversation.Start(w.config())
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	for _, m := range messages {
		sendTurn(w.t, l, m)
	}
	if err := l.Close(); err != nil {
		w.t.Fatal(err)
	}
}

// resume says one more message and returns the numbers of every record.
func (w *world) resume(message string) []int {
	w.t.Helper()
	l, err := conversation.Resume(w.config())
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	sendTurn(w.t, l, message)
	records := l.Follow(w.t.Context(), 0)
	if err := l.Close(); err != nil {
		w.t.Fatal(err)
	}
	var out []int
	for r := range records {
		out = append(out, r.N)
	}
	return out
}

// wantSession checks that there is one session, with its numbers running, and
// that the last launch of Pi went on with its file.
func (w *world) wantSession(numbers []int, items ...string) {
	w.t.Helper()
	r := w.read()
	for i, n := range numbers {
		if n != i+1 {
			w.t.Fatalf("numbers = %v", numbers)
		}
	}
	if len(numbers) != r.Last || r.Skipped != 0 {
		w.t.Errorf("followed %d records, saved %d, skipped %d", len(numbers), r.Last, r.Skipped)
	}
	if got := texts(r.Chat); !slices.Equal(got, items) {
		w.t.Errorf("items = %q, want %q", got, items)
	}
	launches := w.launches()
	want := []string{"--mode", "rpc", "--session", w.file}
	if len(launches) != 2 || !slices.Equal(launches[1], want) {
		w.t.Errorf("launches = %q", launches)
	}
}

func TestConversation(t *testing.T) {
	t.Run("talk, close and resume", func(t *testing.T) {
		w := newWorld(t)
		w.talk("decí hola")
		w.wantSession(w.resume("otra"), "decí hola", "hola", "otra", "hola")
	})

	t.Run("Pi dies in the middle of a turn", func(t *testing.T) {
		w := newWorld(t)
		w.talk("caete")
		if r := w.read(); r.Chat.Turn.Result != chat.Failed {
			t.Fatalf("turn = %+v", r.Chat.Turn)
		}
		w.wantSession(w.resume("seguimos"), "caete", "a medias", "seguimos", "hola")
	})

	t.Run("the file of Pi is gone", func(t *testing.T) {
		w := newWorld(t)
		w.talk("decí hola")
		if err := os.Remove(w.file); err != nil {
			t.Fatal(err)
		}
		for range 2 { // the second time too: the session was released
			l, err := conversation.Resume(w.config())
			if l != nil {
				_ = l.Close()
			}
			if !errors.Is(err, ErrNoSession) {
				t.Fatalf("err = %v", err)
			}
		}
		if got := w.launches(); len(got) != 1 {
			t.Errorf("launches = %q", got)
		}
		if got := texts(w.read().Chat); !slices.Equal(got, []string{"decí hola", "hola"}) {
			t.Errorf("items = %q", got)
		}
	})
}
