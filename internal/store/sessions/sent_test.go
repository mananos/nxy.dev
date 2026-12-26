package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

func TestSent(t *testing.T) {
	root := t.TempDir()
	s := New(root, nil)
	dir := folder(t, "proyecto")

	if got, err := s.Sent(dir, 100); err != nil || len(got) != 0 {
		t.Fatalf("without sessions: %q, %v", got, err)
	}

	say := func(id string, messages ...string) {
		t.Helper()
		l := create(t, s, id, dir)
		var live chat.Chat
		for i, m := range messages {
			time.Sleep(2 * time.Millisecond) // the list goes by time
			write(t, l, &live,
				chat.Event{Type: chat.User, ID: fmt.Sprint("u", i), Text: m},
				chat.Event{Type: chat.Text, ID: fmt.Sprint("t", i), Delta: "respuesta"})
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	say("vieja", "a", "b", "repetido")
	say("rota", "perdido")
	say("nueva", "c", "repetido", "d", "c")
	broken := append([]byte("basura\n"), contents(t, only(t, root, "rota"))...)
	if err := os.WriteFile(only(t, root, "rota"), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(only(t, root, "rota")), "vacia.jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// one that had images is not offered: their data are not kept
	l := create(t, s, "imagenes", dir)
	var live chat.Chat
	write(t, l, &live, chat.Event{Type: chat.User, ID: "i", Text: "mirá [imagen 1]", Images: []chat.Picture{{Width: 1, Height: 1}}})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := s.Sent(dir, 100)
	if want := []string{"a", "b", "repetido", "d", "c"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("Sent = %q, %v; want %q", got, err, want)
	}
	got, err = s.Sent(dir, 3)
	if want := []string{"repetido", "d", "c"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("the last 3 = %q, %v; want %q", got, err, want)
	}
}
