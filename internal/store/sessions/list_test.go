package sessions

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func list(t *testing.T, s *Store, dir string) []session.Entry {
	t.Helper()
	entries, err := s.List(dir)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return entries
}

func ids(entries []session.Entry) string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Header.ID)
	}
	return strings.Join(out, " ")
}

func summaryPath(t *testing.T, root, id string) string {
	t.Helper()
	return strings.TrimSuffix(only(t, root, id), ".jsonl") + ".summary.json"
}

var spoken = []chat.Event{
	{Type: chat.TurnStarted},
	{Type: chat.User, Text: "arreglá   el\nbug"},
	{Type: chat.Model, Model: "opus"},
	{Type: chat.Usage, Usage: &chat.Spend{Input: ptr(10), Output: ptr(5), Cost: ptr(0.5)}},
}

// counted counts the bytes read of a session file.
type counted struct {
	source
	n *int
}

func (c counted) ReadAt(b []byte, off int64) (int, error) {
	n, err := c.source.ReadAt(b, off)
	*c.n += n
	return n, err
}

func TestList(t *testing.T) {
	t.Run("by last activity, with what each one has", func(t *testing.T) {
		root := t.TempDir()
		s, dir := New(root, words.New("es")), folder(t, "p")
		if got := list(t, s, dir); len(got) != 0 {
			t.Fatalf("empty = %+v", got)
		}
		var live chat.Chat
		for _, id := range []string{"done", "crashed", "going"} {
			l := create(t, s, id, dir)
			write(t, l, &live, spoken...)
			if id == "done" {
				write(t, l, &live, ended)
			}
			if id != "going" {
				l.Close()
			}
			time.Sleep(20 * time.Millisecond)
		}
		// another folder is another list
		create(t, s, "other", folder(t, "q")).Close()
		create(t, s, "bad", dir).Close()
		create(t, s, "newer", dir).Close()
		old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		for id, text := range map[string]string{"bad": "garbage\n", "newer": `{"v":99,"id":"newer"}` + "\n"} {
			path := only(t, root, id)
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
		before := contents(t, only(t, root, "crashed"))

		got := list(t, s, dir)
		if ids(got) != "going crashed done bad newer" {
			t.Fatalf("order = %s", ids(got))
		}
		going, crashed, done := got[0], got[1], got[2]
		if !going.Summary.Running {
			t.Fatalf("going = %+v", going.Summary)
		}
		if crashed.Summary.Running || crashed.Summary.Result != chat.Failed {
			t.Fatalf("crashed = %+v", crashed.Summary)
		}
		if done.Summary.Running || done.Summary.Result != chat.Done || done.Err != nil {
			t.Fatalf("done = %+v", done)
		}
		sum := done.Summary
		if sum.Title() != "arreglá el bug" || sum.Model != "opus" || *sum.Usage.Cost != 0.5 || *sum.Usage.Input != 10 || sum.Usage.CacheRead != nil || sum.Usage.Partial || sum.Updated.IsZero() {
			t.Fatalf("summary = %+v", sum)
		}
		if done.Header.Dir != dir || done.Header.Engine != "pi" {
			t.Fatalf("header = %+v", done.Header)
		}
		if got[3].Err == nil || !errors.Is(got[4].Err, session.ErrNewer) {
			t.Fatalf("errors = %v, %v", got[3].Err, got[4].Err)
		}
		if !bytes.Equal(contents(t, only(t, root, "crashed")), before) {
			t.Fatal("List wrote")
		}
		// the lock it tried is free again
		l, _, err := s.Open(dir, "crashed")
		if err != nil {
			t.Fatal(err)
		}
		l.Close()
	})

	t.Run("summary absent, old or broken", func(t *testing.T) {
		root := t.TempDir()
		s, dir := New(root, words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		var live chat.Chat
		write(t, l, &live, spoken...)
		write(t, l, &live, ended)
		path := summaryPath(t, root, "abc") // saved when the turn ended
		old := contents(t, path)
		write(t, l, &live, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Usage, Usage: &chat.Spend{Cost: ptr(1.0)}}, ended)
		l.Close()
		want := list(t, s, dir)
		if len(want) != 1 || *want[0].Summary.Usage.Cost != 1.5 {
			t.Fatalf("want = %+v", want)
		}
		size := len(contents(t, only(t, root, "abc")))
		for name, text := range map[string]string{
			"old":       string(old),
			"broken":    "{{{",
			"empty":     "{}",
			"too far":   `{"size":1000000,"summary":{"first":"otro"}}`,
			"mid line":  `{"size":` + strconv.Itoa(size-3) + `,"summary":{"first":"otro"}}`,
			"in header": `{"size":3,"summary":{"first":"otro"}}`,
		} {
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := list(t, s, dir); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if got := list(t, s, dir); !reflect.DeepEqual(got, want) {
			t.Errorf("absent: %+v", got)
		}
		// writing goes on from the whole file, not from what was cached
		l, _, err := s.Open(dir, "abc")
		if err != nil {
			t.Fatal(err)
		}
		l.Close()
		if got := list(t, s, dir); !reflect.DeepEqual(got, want) {
			t.Errorf("saved again: %+v", got)
		}
		contents(t, path)
	})

	t.Run("does not read what the summary covers", func(t *testing.T) {
		s, dir := New(t.TempDir(), words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		var live chat.Chat
		write(t, l, &live, chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.User, Text: "hola"},
			chat.Event{Type: chat.Text, ID: "1", Delta: strings.Repeat("x", 1<<20)}, ended)
		l.Close()
		read, open := 0, s.openRead
		s.openRead = func(path string) (source, error) {
			f, err := open(path)
			return counted{f, &read}, err
		}
		if got := list(t, s, dir); len(got) != 1 || got[0].Summary.Title() != "hola" {
			t.Fatalf("list = %+v", got)
		}
		if read == 0 || read > 16<<10 {
			t.Fatalf("read %d bytes", read)
		}
	})
}

func TestRename(t *testing.T) {
	root := t.TempDir()
	s, dir := New(root, words.New("es")), folder(t, "p")
	l := create(t, s, "abc", dir)
	var live chat.Chat
	write(t, l, &live, spoken...)
	if err := s.Rename(dir, "abc", "x"); !errors.Is(err, ErrBusy) {
		t.Fatalf("Rename while open = %v", err)
	}
	l.Close()
	before := list(t, s, dir)[0].Summary
	whole := contents(t, only(t, root, "abc"))

	if err := s.Rename(dir, "abc", "  Otro\ttítulo "); err != nil {
		t.Fatalf("Rename = %v", err)
	}
	got := list(t, s, dir)[0].Summary
	if got.Title() != "Otro título" || !got.Updated.Equal(before.Updated) {
		t.Fatalf("summary = %+v", got)
	}
	after := contents(t, only(t, root, "abc"))
	if !bytes.HasPrefix(after, whole) || bytes.Count(after[len(whole):], []byte("\n")) != 1 {
		t.Fatalf("added = %q", after)
	}
	if r := read(t, s, dir, "abc"); r.Last != len(spoken)+1 {
		t.Fatalf("Last = %d", r.Last)
	}
	if err := s.Rename(dir, "abc", ""); err != nil {
		t.Fatal(err)
	}
	if got := list(t, s, dir)[0].Summary.Title(); got != "arreglá el bug" {
		t.Fatalf("title = %q", got)
	}
	if err := s.Rename(dir, "none", "x"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Rename of nothing = %v", err)
	}
	if err := s.Rename(dir, "../x", "x"); err == nil {
		t.Fatal("bad id")
	}
}

func TestDelete(t *testing.T) {
	root := t.TempDir()
	s, dir := New(root, words.New("es")), folder(t, "p")
	engine := filepath.Join(t.TempDir(), "engine.jsonl")
	if err := os.WriteFile(engine, []byte("pi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := create(t, s, "abc", dir)
	var live chat.Chat
	write(t, l, &live, chat.Event{Type: chat.Session, Session: engine})
	create(t, s, "abcd", dir).Close()
	if err := s.Delete(dir, "abc"); !errors.Is(err, ErrBusy) {
		t.Fatalf("Delete while open = %v", err)
	}
	only(t, root, "abc")
	l.Close()
	project := filepath.Dir(only(t, root, "abc"))

	if err := s.Delete(dir, "abc"); err != nil {
		t.Fatalf("Delete = %v", err)
	}
	left, err := filepath.Glob(filepath.Join(project, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range left {
		if strings.HasPrefix(filepath.Base(p), "abc.") {
			t.Errorf("left %s", p)
		}
	}
	if ids(list(t, s, dir)) != "abcd" {
		t.Fatalf("list = %s", ids(list(t, s, dir)))
	}
	if string(contents(t, engine)) != "pi\n" || contents(t, filepath.Join(project, "abcd.summary.json")) == nil {
		t.Fatal("touched what was not of it")
	}
	if err := s.Delete(dir, "abc"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second Delete = %v", err)
	}
	if err := s.Delete(dir, "../x"); err == nil {
		t.Fatal("bad id")
	}
}

func ptr[T any](v T) *T { return &v }

func TestDeleteWithEngine(t *testing.T) {
	root := t.TempDir()
	s, dir := New(root, words.New("es")), folder(t, "p")
	l := create(t, s, "abc", dir)
	var live chat.Chat
	write(t, l, &live, chat.Event{Type: chat.Session, Session: "uno.jsonl"},
		chat.Event{Type: chat.Session, Session: "dos.jsonl"}, chat.Event{Type: chat.Session, Session: "uno.jsonl"})
	var got []string
	calls := 0
	note := func(err error) func([]string) error {
		return func(files []string) error { got, calls = files, calls+1; return err }
	}
	if err := s.DeleteWithEngine(dir, "abc", note(nil)); !errors.Is(err, ErrBusy) || calls != 0 {
		t.Fatalf("while open = %v, %d calls", err, calls)
	}
	l.Close()
	failed := errors.New("no")
	if err := s.DeleteWithEngine(dir, "abc", note(failed)); !errors.Is(err, failed) {
		t.Fatalf("when the engine fails = %v", err)
	}
	if len(read(t, s, dir, "abc").Records) != 3 || ids(list(t, s, dir)) != "abc" {
		t.Fatal("something of it is gone")
	}
	// the lock is held while the engine removes its files
	held := func([]string) error {
		if _, _, err := s.Open(dir, "abc"); !errors.Is(err, ErrBusy) {
			t.Errorf("Open meanwhile = %v", err)
		}
		return nil
	}
	if err := s.DeleteWithEngine(dir, "abc", held); err != nil {
		t.Fatal(err)
	}
	if list := list(t, s, dir); len(list) != 0 {
		t.Fatalf("list = %s", ids(list))
	}
	if !slices.Equal(got, []string{"uno.jsonl", "dos.jsonl"}) {
		t.Fatalf("files = %q", got)
	}

	// a damaged one can be deleted too
	create(t, s, "rota", dir).Close()
	file := only(t, root, "rota")
	if err := os.WriteFile(file, []byte("{\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWithEngine(dir, "rota", note(nil)); err != nil || len(got) != 0 {
		t.Fatalf("damaged = %v, %q", err, got)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("left: %v", err)
	}
}
