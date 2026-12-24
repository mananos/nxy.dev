package sessions

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// testdata/saved-es.jsonl is a chat saved before the shell had two languages:
// with notices in Spanish, a turn that was cut, a title and a turn left open.
func TestSavedChatInBothLanguages(t *testing.T) {
	const old = "La charla se cortó antes de que terminara el turno."
	data, err := os.ReadFile(filepath.Join("testdata", "saved-es.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))

	for lang, cut := range map[string]string{
		"es": old,
		"en": "The chat was cut off before the turn finished.",
	} {
		t.Run(lang, func(t *testing.T) {
			root, dir := t.TempDir(), folder(t, "p")
			s := New(root, words.New(lang))
			path := filepath.Join(s.project(dir), "guardada.jsonl")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}

			list, err := s.List(dir)
			if err != nil || len(list) != 1 || list[0].Err != nil || list[0].Summary.Title() != "Lo del login" {
				t.Fatalf("List = %+v, %v", list, err)
			}
			history := func(c chat.Chat) {
				t.Helper()
				var said []string
				for _, it := range c.Items {
					said = append(said, it.Text)
				}
				for i, want := range []string{"arreglá el login", "Pi avisó que el proveedor está lento"} {
					if i >= len(said) || said[i] != want {
						t.Fatalf("items = %q", said)
					}
				}
				if c.Turn.Running || c.Turn.Result != chat.Failed || c.Turn.Error != cut {
					t.Errorf("turn = %+v, want the error %q", c.Turn, cut)
				}
			}
			history(read(t, s, dir, "guardada").Chat)

			l, r, err := s.Open(dir, "guardada")
			if err != nil {
				t.Fatal(err)
			}
			history(r.Chat)
			var live chat.Chat
			write(t, l, &live, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u3", Text: "de nuevo"})
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.HasPrefix(after, data) {
				t.Fatalf("the history changed: %v\n%s", err, after)
			}
			if !bytes.Contains(after[len(data):], []byte(cut)) || !bytes.Contains(after, []byte(old)) {
				t.Errorf("saved:\n%s", after)
			}
		})
	}
}
