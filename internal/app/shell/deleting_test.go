package shell

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// shredder is a shelf whose sessions can be deleted, as the test decides.
type shredder struct {
	*shelf
	asked chan string
	warns map[string]error
	fails map[string]error
}

func (s *shredder) Delete(id string) (error, error) {
	s.asked <- id
	if err := s.fails[id]; err != nil {
		return nil, err
	}
	s.entries = slices.DeleteFunc(slices.Clone(s.entries), func(e session.Entry) bool { return e.Header.ID == id })
	return s.warns[id], nil
}

func TestDeleteSession(t *testing.T) {
	const down, del = "\x1b[B", "\x1b[3~"
	const up = "\x1b[A"
	open := func(t *testing.T) (*world, *shredder) {
		now := time.Now()
		at := func(id, title string, when time.Time) session.Entry {
			e := entry(id, title)
			e.Summary.Updated = when
			return e
		}
		s := &shredder{shelf: newShelf(at("ahora", "La de ahora", now), at("a", "Probar el router", now),
			at("b", "La de ayer", now.AddDate(0, 0, -1)), at("c", "La vieja", time.Date(2020, 12, 23, 12, 0, 0, 0, time.Local))),
			asked: make(chan string, 10), warns: map[string]error{}, fails: map[string]error{}}
		w := startWith(t, newEngine(), Config{Sessions: s, ID: "ahora"})
		w.tall()
		w.type_("/sessions\r")
		w.expect("Elegí la charla")
		w.expect("Supr borrar")
		return w, s
	}
	untouched := func(t *testing.T, s *shredder) {
		t.Helper()
		select {
		case id := <-s.asked:
			t.Fatalf("deleted %q", id)
		case <-time.After(100 * time.Millisecond):
		}
	}
	asked := func(t *testing.T, s *shredder, want string) {
		t.Helper()
		select {
		case got := <-s.asked:
			if got != want {
				t.Fatalf("deleted %q, want %q", got, want)
			}
		case <-time.After(wait):
			t.Fatalf("%q was not deleted", want)
		}
	}

	t.Run("dates", func(t *testing.T) {
		w, _ := open(t)
		for _, text := range []string{"hoy ", "ayer", "23 dic 2020"} {
			if !strings.Contains(w.frame(), text) {
				t.Fatalf("no %q:\n%s", text, w.frame())
			}
		}
	})

	t.Run("No is the one marked, and Esc does not delete", func(t *testing.T) {
		w, s := open(t)
		w.type_(down + del)
		w.expect("¿Borrar «Probar el router»?")
		w.expect("No se puede deshacer.")
		w.expect("Sí, borrarla")
		w.expect("› No")
		w.expect("Esc no borra")
		w.type_("\r")
		untouched(t, s)
		w.expect("Supr borrar")
		w.type_(del)
		w.expect("¿Borrar")
		w.type_(up + "\x1b")
		time.Sleep(4 * input.EscWait)
		untouched(t, s)
		if got := w.frame(); strings.Contains(got, "¿Borrar") || !strings.Contains(got, "Elegí la charla") {
			t.Fatalf("frame:\n%s", got)
		}
		select {
		case id := <-s.switched:
			t.Fatalf("opened %q", id)
		default:
		}
	})

	t.Run("yes deletes it and the list stays", func(t *testing.T) {
		w, s := open(t)
		w.type_(down + del)
		w.expect("¿Borrar")
		w.type_(up + "\r")
		asked(t, s, "a")
		w.expect("Borré «Probar el router»")
		if got := w.frame(); strings.Count(got, "Probar el router") != 1 || !strings.Contains(got, "La de ayer") {
			t.Fatalf("frame:\n%s", got)
		}
	})

	t.Run("a copy of the engine that stays is told", func(t *testing.T) {
		w, s := open(t)
		s.warns["a"] = errors.New("quedó el archivo")
		w.type_(down + del)
		w.expect("¿Borrar")
		w.type_(up + "\r")
		asked(t, s, "a")
		w.expect("quedó el archivo")
	})

	t.Run("one that cannot be deleted stays and why is told", func(t *testing.T) {
		w, s := open(t)
		s.fails["a"] = errors.New("abierta en otra ventana")
		w.type_(down + del)
		w.expect("¿Borrar")
		w.type_(up + "\r")
		asked(t, s, "a")
		w.expect("No borré «Probar el router»: abierta en otra ventana")
		if got := w.frame(); strings.Count(got, "Probar el router") != 2 || !strings.Contains(got, "Elegí la charla") {
			t.Fatalf("frame:\n%s", got)
		}
	})

	t.Run("the open one is not deleted", func(t *testing.T) {
		w, s := open(t)
		w.type_(del)
		w.expect("abierta acá")
		if strings.Contains(w.frame(), "¿Borrar") {
			t.Fatalf("asked:\n%s", w.frame())
		}
		untouched(t, s)
	})
}
