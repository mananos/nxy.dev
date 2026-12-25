package shell

import (
	"strings"
	"testing"
	"time"
)

// slowShelf gives the messages of before once the test lets it.
type slowShelf struct {
	*shelf
	gate  chan struct{}
	older []string
}

func (s slowShelf) Sent(int) ([]string, error) {
	<-s.gate
	return s.older, nil
}

func TestHistoryAfterReopen(t *testing.T) {
	const up, down = "\x1b[A", "\x1b[B"
	store := slowShelf{newShelf(), make(chan struct{}), []string{"vieja-uno", "vieja-dos"}}
	w := startWith(t, newEngine(), Config{Sessions: store})

	// opening does not wait for them
	w.type_("escrita\r")
	w.gets("escrita")
	w.accept(nil)
	w.type_("borrador")
	w.expect("borrador")
	close(store.gate)

	shows := func(text string) bool {
		for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if strings.Contains(w.frame(), text) {
				return true
			}
		}
		return false
	}
	step := func(key, want string) {
		t.Helper()
		w.type_(key)
		if !shows(want) {
			t.Fatalf("%q not seen:\n%s", want, w.frame())
		}
	}
	step(up, "escrita")
	// until they are loaded there is nothing older
	for end := time.Now().Add(wait); ; {
		w.type_(up)
		if shows("vieja-dos") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the messages of before never came:\n%s", w.frame())
		}
	}
	step(up, "vieja-uno")
	step(down, "vieja-dos")
	step(down, "escrita")
	step(down, "borrador")
	w.type_("\x03\x03\x03")
	w.leaves()
}
