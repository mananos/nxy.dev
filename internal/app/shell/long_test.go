package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// quiet is a terminal that keeps nothing of what is written on it: it only
// counts, so that what is timed is the shell.
type quiet struct {
	input                   chan []byte
	written, looked, titles atomic.Int64
}

func (q *quiet) Input() <-chan []byte { return q.input }
func (q *quiet) Lend(run func()) error {
	run()
	return nil
}
func (q *quiet) Full(bool) error   { return nil }
func (q *quiet) Copy(string) error { return nil }
func (q *quiet) Paste(bool) (string, []byte, error) {
	return "", nil, nil
}
func (q *quiet) TakesCtrlV() bool { return false }

func (q *quiet) Size() (int, int, error) {
	q.looked.Add(1)
	return 130, 40, nil
}

func (q *quiet) Write(p []byte) (int, error) {
	q.written.Add(int64(len(p)))
	return len(p), nil
}

// messages is a conversation of n of them, half of the person and half answered,
// each answer with what the model thought, a step with a long output and a table.
func messages(n int, running bool) chat.Chat {
	var c chat.Chat
	output := strings.Repeat("una fila de la salida\n", 10)
	for i := range n / 2 {
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.Apply(chat.Event{Type: chat.User, ID: fmt.Sprint("u", i), Text: "una pregunta"})
		c.Apply(chat.Event{Type: chat.Thinking, ID: fmt.Sprint("p", i), Text: "primero miro\ny después contesto"})
		c.Apply(chat.Event{Type: chat.ToolStarted, ID: fmt.Sprint("s", i), Tool: "bash", Action: chat.ActionRun, Input: json.RawMessage(`{"command":"ls"}`)})
		c.Apply(chat.Event{Type: chat.ToolEnded, ID: fmt.Sprint("s", i), Text: output})
		c.Apply(chat.Event{Type: chat.Text, ID: fmt.Sprint("t", i), Delta: "una respuesta\n\n| columna | otra |\n|---|---|\n| uno | dos |\n\n- con su lista"})
		c.Apply(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	}
	if running {
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.Apply(chat.Event{Type: chat.Text, ID: "now", Delta: "en eso"})
	}
	return c
}

// over is a shell on c that writes on a quiet terminal. key returns once the
// shell takes it, which is once it is done with the one before.
func over(t *testing.T, c chat.Chat, config Config) (q *quiet, key func(string)) {
	t.Helper()
	q = &quiet{input: make(chan []byte)}
	config.Screen, config.Chat, config.Words, config.Guard = q, snapshotted{&catalog{engine: newEngine()}, c}, words.New("es"), -1
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() { done <- Run(ctx, config) }()
	return q, func(keys string) {
		t.Helper()
		select {
		case q.input <- []byte(keys):
		case <-time.After(wait):
			t.Fatal("the shell does not read keys")
		}
	}
}

// noticed is how long a key may take to be seen without it being felt.
const noticed = 100 * time.Millisecond

func TestLongChatKey(t *testing.T) {
	// searching, jumping, folding and opening are seen at once with 5000 messages
	t.Run("search, jump, fold and open", func(t *testing.T) {
		q, key := over(t, messages(5000, false), Config{NoAnimation: true})
		// seen is how long the key takes to change what is on the terminal
		seen := func(keys string) time.Duration {
			t.Helper()
			before, began := q.written.Load(), time.Now()
			key(keys)
			for q.written.Load() == before {
				if time.Since(began) > wait {
					t.Fatalf("%q changes nothing", keys)
				}
				time.Sleep(time.Millisecond)
			}
			took := time.Since(began)
			key("") // the shell is done with it
			return took
		}
		key("")
		time.Sleep(200 * time.Millisecond)
		steps := []struct{ name, keys string }{
			{"open the search", "\x06"},
			{"search a letter", "c"},
			{"search another", "o"},
			{"the one before", "\x1b[A"},
			{"the one after", "\x1b[B"},
			{"close the search", "\x1b"},
			{"the message before", "\x1b[1;5A"},
			{"the message after", "\x1b[1;5B"},
			{"open what is long", "\x0f"},
			{"fold it", "\x0f"},
			{"open what was thought", "\x14"},
			{"fold that", "\x14"},
		}
		best := make([]time.Duration, len(steps))
		for round := 0; round < 9 && (round < 3 || slices.Max(best) > noticed); round++ {
			for i, s := range steps {
				took := seen(s.keys)
				if round == 0 || took < best[i] {
					best[i] = took
				}
			}
		}
		for i, s := range steps {
			if best[i] > noticed {
				t.Errorf("to %s takes %v with 5000 messages", s.name, best[i])
			}
		}
	})

	// keys times 100 of them on a shell of n messages
	keys := func(t *testing.T, n int, running bool) func() time.Duration {
		_, key := over(t, messages(n, running), Config{NoAnimation: true})
		return func() time.Duration {
			began := time.Now()
			for range 50 {
				key("a")
				key("\x7f")
			}
			return time.Since(began)
		}
	}
	for name, running := range map[string]bool{"at rest": false, "with a turn under way": true} {
		t.Run(name, func(t *testing.T) {
			short, long := keys(t, 50, running), keys(t, 5000, running)
			short()
			long()
			// The best round of each, for what else the machine does not to
			// count; they take turns, so that a busy while falls on both. A
			// loaded machine is given more rounds: a shell that does grow slow
			// is over the limit in all of them.
			best, slow := short(), long()
			for i := 1; i < 60 && (i < 9 || slow > best*3/2); i++ {
				best, slow = min(best, short()), min(slow, long())
			}
			if slow > best*3/2 {
				t.Errorf("100 keys take %v with 5000 messages and %v with 50", slow, best)
			}
		})
	}
}

func TestIdle(t *testing.T) {
	q, key := over(t, messages(50, false), Config{})
	key("")
	time.Sleep(200 * time.Millisecond) // what is read apart on opening is in
	written, looked, titles := q.written.Load(), q.looked.Load(), q.titles.Load()
	if titles == 0 {
		t.Error("the window has no title")
	}
	time.Sleep(1500 * time.Millisecond)
	if n := q.written.Load() - written; n != 0 {
		t.Errorf("at rest it writes %d bytes", n)
	}
	if n := q.titles.Load() - titles; n != 0 {
		t.Errorf("at rest it sets the title %d times", n)
	}
	// one look each restEvery, not at the pace of something running
	if n := q.looked.Load() - looked; n > 12 {
		t.Errorf("at rest it looks at the terminal %d times in 1.5s", n)
	}
}
