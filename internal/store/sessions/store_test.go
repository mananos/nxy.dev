package sessions

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// folder makes a folder to open conversations in.
func folder(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func header(id, dir string) session.Header {
	return session.Header{ID: id, Dir: dir, Engine: "pi", Created: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)}
}

func create(t *testing.T, s *Store, id, dir string) *Log {
	t.Helper()
	l, err := s.Create(header(id, dir))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// write saves the events and applies them to live, as a conversation does.
func write(t *testing.T, l *Log, live *chat.Chat, events ...chat.Event) {
	t.Helper()
	for _, e := range events {
		r, err := l.Append(e)
		if err != nil {
			t.Fatalf("Append: %v", err)
		}
		live.ApplyAt(e, r.At)
	}
}

func read(t *testing.T, s *Store, dir, id string) session.Replayed {
	t.Helper()
	r, err := s.Read(dir, id)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return r
}

// only is the path of the one session file called id under root.
func only(t *testing.T, root, id string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(root, "*", id+".jsonl"))
	if err != nil || len(found) != 1 {
		t.Fatalf("files of %s = %v, %v", id, found, err)
	}
	return found[0]
}

func contents(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func appendBytes(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

var turn = []chat.Event{
	{Type: chat.TurnStarted},
	{Type: chat.User, Text: "hola <mundo>"},
	{Type: chat.Text, ID: "1", Delta: "qué "},
	{Type: chat.Text, ID: "1", Delta: "tal"},
}

var ended = chat.Event{Type: chat.TurnEnded, Result: chat.Done}

// halfFile writes only part of a line and fails.
type halfFile struct{ file }

func (h halfFile) WriteAt(b []byte, off int64) (int, error) {
	n, _ := h.file.WriteAt(b[:len(b)/2], off)
	return n, errors.New("disk full")
}

func TestStore(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "sessions")
		s, dir := New(root, words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		var live chat.Chat
		write(t, l, &live, turn...)
		write(t, l, &live, ended)
		rec, err := l.Rename("un título")
		if err != nil || rec.N != len(turn)+2 || rec.At.IsZero() {
			t.Fatalf("Rename = %+v, %v", rec, err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		if _, err := l.Append(ended); err == nil {
			t.Fatal("Append after Close")
		}
		r := read(t, s, dir, "abc")
		if !reflect.DeepEqual(r.Chat, live) {
			t.Fatalf("chat = %+v, want %+v", r.Chat, live)
		}
		want := header("abc", dir)
		want.Version = session.Version
		if r.Header != want || r.Last != len(turn)+2 || r.Skipped != 0 {
			t.Fatalf("replayed = %+v", r)
		}
		lines := bytes.Split(bytes.TrimSuffix(contents(t, only(t, root, "abc")), []byte("\n")), []byte("\n"))
		if len(lines) != r.Last+1 {
			t.Fatalf("lines = %d", len(lines))
		}
		for i, line := range lines[1:] {
			rec, err := session.ReadRecord(line)
			if err != nil || rec.N != i+1 || rec.At.IsZero() {
				t.Fatalf("line %d = %+v, %v", i+1, rec, err)
			}
		}
		if runtime.GOOS != "windows" {
			path := only(t, root, "abc")
			for p, mode := range map[string]os.FileMode{
				root: 0o700, filepath.Dir(path): 0o700,
				path: 0o600, strings.TrimSuffix(path, ".jsonl") + ".lock": 0o600,
			} {
				info, err := os.Stat(p)
				if err != nil || info.Mode().Perm() != mode {
					t.Errorf("%s: %v, %v, want %v", p, info.Mode().Perm(), err, mode)
				}
			}
		}
	})

	t.Run("a header without a date gets one", func(t *testing.T) {
		s, dir, before := New(t.TempDir(), words.New("es")), folder(t, "p"), time.Now()
		l, err := s.Create(session.Header{ID: "s1", Dir: dir, Engine: "pi"})
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if got := read(t, s, dir, "s1").Header.Created; got.Before(before.Add(-time.Second)) || got.After(time.Now()) {
			t.Fatalf("created = %s, want now", got)
		}
	})

	t.Run("bad ids and existing sessions", func(t *testing.T) {
		base := t.TempDir()
		s, dir := New(filepath.Join(base, "sessions"), words.New("es")), folder(t, "p")
		for _, id := range []string{"", "../x", "a/b", `a\b`, "con"} {
			if _, err := s.Create(header(id, dir)); err == nil {
				t.Errorf("Create(%q) worked", id)
			}
			if _, _, err := s.Open(dir, id); err == nil {
				t.Errorf("Open(%q) worked", id)
			}
			if _, err := s.Read(dir, id); err == nil {
				t.Errorf("Read(%q) worked", id)
			}
		}
		if entries, _ := os.ReadDir(base); len(entries) != 0 {
			t.Fatalf("a bad id left %v", entries)
		}
		if _, _, err := s.Open(dir, "none"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Open of nothing = %v", err)
		}
		if _, err := s.Read(dir, "none"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Read of nothing = %v", err)
		}
		l := create(t, s, "abc", dir)
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Create(header("abc", dir)); !errors.Is(err, os.ErrExist) {
			t.Fatalf("Create over another = %v", err)
		}
		if read(t, s, dir, "abc").Header.ID != "abc" {
			t.Fatal("the first one was touched")
		}
	})

	t.Run("cut last line", func(t *testing.T) {
		root := t.TempDir()
		s, dir := New(root, words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		var live chat.Chat
		write(t, l, &live, turn...)
		write(t, l, &live, ended)
		l.Close()
		path := only(t, root, "abc")
		whole := contents(t, path)
		appendBytes(t, path, `{"n":6,"at":"2026-12-2`)

		if r := read(t, s, dir, "abc"); !reflect.DeepEqual(r.Chat, live) {
			t.Fatalf("chat = %+v", r.Chat)
		}
		l, r, err := s.Open(dir, "abc")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if !reflect.DeepEqual(r.Chat, live) || !bytes.Equal(contents(t, path), whole) {
			t.Fatalf("the cut line stayed: %q", contents(t, path))
		}
		write(t, l, &live, chat.Event{Type: chat.User, Text: "sigo"})
		r = read(t, s, dir, "abc")
		if !reflect.DeepEqual(r.Chat, live) || r.Last != len(turn)+2 || r.Skipped != 0 {
			t.Fatalf("after appending = %+v", r)
		}
	})

	t.Run("open turn", func(t *testing.T) {
		root := t.TempDir()
		s, dir := New(root, words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		var live chat.Chat
		write(t, l, &live, turn...)
		path := only(t, root, "abc")

		// somebody is writing it: it is going on, and it can be read
		if r := read(t, s, dir, "abc"); !r.Chat.Turn.Running || !reflect.DeepEqual(r.Chat, live) {
			t.Fatalf("while written = %+v", r.Chat)
		}
		start := time.Now()
		if _, _, err := s.Open(dir, "abc"); !errors.Is(err, ErrBusy) {
			t.Fatalf("second writer = %v", err)
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("the retry is not short")
		}
		l.Close()

		// nobody has it: the turn failed
		before := contents(t, path)
		closed := read(t, s, dir, "abc")
		if closed.Chat.Turn.Running || closed.Chat.Turn.Result != chat.Failed {
			t.Fatalf("turn = %+v", closed.Chat.Turn)
		}
		if !bytes.Equal(contents(t, path), before) {
			t.Fatal("Read wrote")
		}

		// opening it to write saves the closing
		l, r, err := s.Open(dir, "abc")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if !reflect.DeepEqual(r.Chat, closed.Chat) || r.Last != len(turn)+1 {
			t.Fatalf("Open = %+v", r)
		}
		if got := read(t, s, dir, "abc"); !reflect.DeepEqual(got.Chat, closed.Chat) || got.Last != r.Last {
			t.Fatalf("saved = %+v", got)
		}
		if rec, err := l.Append(chat.Event{Type: chat.User, Text: "sigo"}); err != nil || rec.N != r.Last+1 {
			t.Fatalf("Append = %+v, %v", rec, err)
		}
	})

	t.Run("lock being released", func(t *testing.T) {
		s, dir := New(t.TempDir(), words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		for {
			start, free := time.Now(), make(chan time.Duration, 1)
			go func() {
				time.Sleep(30 * time.Millisecond)
				l.Close()
				free <- time.Since(start)
			}()
			again, _, err := s.Open(dir, "abc")
			late := <-free > lockWait/2 // a busy machine, not Open
			if err == nil {
				again.Close()
				return
			}
			if !late {
				t.Fatalf("Open = %v", err)
			}
			if l, _, err = s.Open(dir, "abc"); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("half a write is undone", func(t *testing.T) {
		root := t.TempDir()
		s, dir := New(root, words.New("es")), folder(t, "p")
		l := create(t, s, "abc", dir)
		var live chat.Chat
		write(t, l, &live, turn...)
		path := only(t, root, "abc")
		before := contents(t, path)
		good := l.f
		l.f = halfFile{good}
		if _, err := l.Append(ended); err == nil {
			t.Fatal("Append did not fail")
		}
		if !bytes.Equal(contents(t, path), before) {
			t.Fatalf("half a line stayed: %q", contents(t, path))
		}
		l.f = good
		if rec, err := l.Append(ended); err != nil || rec.N != len(turn)+1 {
			t.Fatalf("Append = %+v, %v", rec, err)
		}
	})

	t.Run("a damaged file does not take the others", func(t *testing.T) {
		root := t.TempDir()
		s, dir := New(root, words.New("es")), folder(t, "p")
		for _, id := range []string{"bad", "newer", "good"} {
			create(t, s, id, dir).Close()
		}
		if err := os.WriteFile(only(t, root, "bad"), []byte("\x00\x00garbage\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		newer := []byte(`{"v":99,"id":"newer"}` + "\n" + `{"half`)
		if err := os.WriteFile(only(t, root, "newer"), newer, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read(dir, "bad"); err == nil {
			t.Fatal("read a damaged header")
		}
		if _, _, err := s.Open(dir, "bad"); err == nil {
			t.Fatal("opened a damaged header")
		}
		if _, _, err := s.Open(dir, "newer"); !errors.Is(err, session.ErrNewer) {
			t.Fatalf("Open of a newer one = %v", err)
		}
		if !bytes.Equal(contents(t, only(t, root, "newer")), newer) {
			t.Fatal("touched a file of a newer version")
		}
		// a failed Open leaves no lock behind
		if _, _, err := s.Open(dir, "newer"); !errors.Is(err, session.ErrNewer) {
			t.Fatalf("second Open = %v", err)
		}
		l, _, err := s.Open(dir, "good")
		if err != nil {
			t.Fatal(err)
		}
		l.Close()
	})

	t.Run("spaces, accents and symlinks", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "mis charlas ñ")
		s, dir := New(root, words.New("es")), folder(t, "Proyecto con espacios y acentós")
		create(t, s, "abc", dir).Close()
		if name := filepath.Base(filepath.Dir(only(t, root, "abc"))); !strings.Contains(strings.ToLower(name), "acentós") {
			t.Fatalf("project directory = %s", name)
		}
		if read(t, s, dir+string(filepath.Separator), "abc").Header.Dir != dir {
			t.Fatal("trailing separator")
		}
		if runtime.GOOS == "windows" {
			read(t, s, strings.ToUpper(dir), "abc")
		}
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(dir, link); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
		read(t, s, link, "abc")
		create(t, s, "def", link).Close()
		read(t, s, dir, "def")
	})
}
