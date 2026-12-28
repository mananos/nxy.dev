package shell

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/screentest"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const wait = 10 * time.Second

// sequences are the orders for a terminal.
var sequences = regexp.MustCompile("\x1b\\[[0-9;?]*[@-~]")

// The orders of the full screen, as the terminal writes them.
const (
	fullOn  = "\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?25l\x1b[>4;2m\x1b[>1u"
	fullOff = "\x1b[<u\x1b[>4m\x1b[?25h\x1b[?1006l\x1b[?1002l\x1b[?1049l"
)

// screen is a terminal that keeps what is seen on it, and all that was written.
type screen struct {
	input      chan []byte
	mu         sync.Mutex
	out        []byte
	log        strings.Builder // what was seen on it, all along
	seen       int
	shown      *screentest.Screen
	cols, rows int      // 100 by 30 if not set
	broken     error    // of every Write from now on
	titles     []string // given to Title
	chimes     int      // calls of Chime
	tones      []string // given to Chime
	order      []string // the titles and the lends, as they came
}

func (s *screen) Input() <-chan []byte { return s.input }

func (s *screen) size() (int, int) {
	if s.cols == 0 {
		return 100, 30
	}
	return s.cols, s.rows
}

func (s *screen) Size() (int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cols, rows := s.size()
	return cols, rows, nil
}

func (s *screen) Lend(run func()) error {
	s.mu.Lock()
	s.order = append(s.order, "lend")
	s.mu.Unlock()
	run()
	return nil
}

func (s *screen) Full(on bool) error {
	sequences := fullOff
	if on {
		sequences = fullOn
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.write([]byte(sequences))
	return nil
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != nil {
		return 0, s.broken
	}
	s.write(p)
	return len(p), nil
}

// write is Write with the lock held.
func (s *screen) write(p []byte) {
	if s.shown == nil {
		s.shown = screentest.New(s.size())
	}
	s.out = append(s.out, p...)
	// a frame sends only the cells that changed: what is logged of it is each of
	// its rows that did, whole
	if !strings.Contains(string(p), "\x1b[?2026h") {
		_, _ = s.shown.Write(p)
		s.log.WriteString(sequences.ReplaceAllString(string(p), ""))
		return
	}
	cells := func() (out [][]screentest.Cell) {
		cols, rows := s.shown.Size()
		for y := range rows {
			var r []screentest.Cell
			for x := range cols {
				r = append(r, s.shown.Cell(y, x))
			}
			out = append(out, r)
		}
		return out
	}
	before := cells()
	_, _ = s.shown.Write(p)
	for y, r := range cells() {
		if !slices.Equal(r, before[y]) {
			s.log.WriteString("\n" + s.shown.Row(y))
		}
	}
}

// text is all that was written, without the orders.
func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log.String()
}

// visible is what the screen shows now.
func (s *screen) visible() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return ""
	}
	return s.shown.Text()
}

// engine is a conversation whose answers the test decides.
type engine struct {
	records chan session.Record
	sent    chan string // every message given to Send
	offered []chat.CommandInfo
	results chan error    // what each Send returns, once the test says so
	stops   chan struct{} // one per Stop call
	stopped chan chat.Pending
	answers chan answered
	n       int
}

func (e *engine) Snapshot() (chat.Chat, int)                        { return chat.Chat{}, 0 }
func (e *engine) Follow(context.Context, int) <-chan session.Record { return e.records }

func (e *engine) Send(text string, _ ...chat.Image) error {
	e.sent <- text
	return <-e.results
}

func (e *engine) SendLater(text string, images ...chat.Image) error {
	return e.Send(later+text, images...)
}

func (e *engine) Withdraw(string, bool) (bool, error) { return false, nil }

func (e *engine) Stop() chat.Pending {
	e.stops <- struct{}{}
	return <-e.stopped
}

func (e *engine) Models() ([]chat.ModelInfo, error)     { return nil, nil }
func (e *engine) SetModel(string, string) error         { return nil }
func (e *engine) Efforts() ([]string, error)            { return nil, nil }
func (e *engine) SetEffort(string) error                { return nil }
func (e *engine) SetMode(chat.Mode) error               { return nil }
func (e *engine) Commands() ([]chat.CommandInfo, error) { return e.offered, nil }
func (e *engine) Rename(string) error                   { return nil }
func (e *engine) Title() string                         { return "" }
func (e *engine) Restart() error                        { return nil }

func (e *engine) Providers(string) ([]chat.Provider, error) {
	return nil, nil
}

type world struct {
	t      *testing.T
	screen *screen
	engine *engine
	done   chan error
}

func start(t *testing.T) *world {
	t.Helper()
	return startGuarded(t, -1)
}

// startGuarded is a shell that takes keys for a question only after guard.
func startGuarded(t *testing.T, guard time.Duration) *world {
	t.Helper()
	w := &world{
		t:      t,
		screen: &screen{input: make(chan []byte)},
		engine: &engine{
			records: make(chan session.Record),
			sent:    make(chan string, 10),
			results: make(chan error),
			stops:   make(chan struct{}, 10),
			stopped: make(chan chat.Pending),
			answers: make(chan answered, 10),
		},
		done: make(chan error, 1),
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		w.done <- Run(ctx, Config{Screen: w.screen, Chat: w.engine, Words: words.New("es"), NoColor: true, Guard: guard})
	}()
	return w
}

func (w *world) type_(keys string) {
	w.t.Helper()
	select {
	case w.screen.input <- []byte(keys):
	case <-time.After(wait):
		w.t.Fatalf("the shell does not read keys:\n%s", w.screen.text())
	}
}

func (w *world) happen(events ...chat.Event) {
	w.t.Helper()
	for _, e := range events {
		w.engine.n++
		select {
		case w.engine.records <- session.Record{N: w.engine.n, Event: &e}:
		case <-time.After(wait):
			w.t.Fatalf("the shell does not read records:\n%s", w.screen.text())
		}
	}
}

// frame is what is seen now.
func (w *world) frame() string { return w.screen.visible() }

// expect waits for text to show up after the last one expected.
func (w *world) expect(text string) {
	w.t.Helper()
	for end := time.Now().Add(wait); ; time.Sleep(5 * time.Millisecond) {
		all := w.screen.text()
		if i := strings.Index(all[w.screen.seen:], text); i >= 0 {
			w.screen.seen += i + len(text)
			return
		}
		if time.Now().After(end) {
			w.t.Fatalf("%q not seen:\n%s", text, all)
		}
	}
}

func (w *world) gets(text string) {
	w.t.Helper()
	select {
	case got := <-w.engine.sent:
		if got != text {
			w.t.Fatalf("sent %q, want %q", got, text)
		}
	case <-time.After(wait):
		w.t.Fatalf("%q was not sent:\n%s", text, w.screen.text())
	}
}

func (w *world) nothingSent() {
	w.t.Helper()
	select {
	case got := <-w.engine.sent:
		w.t.Fatalf("sent %q too soon", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func (w *world) accept(err error) {
	w.t.Helper()
	select {
	case w.engine.results <- err:
	case <-time.After(wait):
		w.t.Fatal("no Send waits")
	}
}

func (w *world) asked() {
	w.t.Helper()
	select {
	case <-w.engine.stops:
	case <-time.After(wait):
		w.t.Fatalf("Stop was not called:\n%s", w.screen.text())
	}
}

func (w *world) leaves() {
	w.t.Helper()
	select {
	case err := <-w.done:
		if err != nil {
			w.t.Fatal(err)
		}
	case <-time.After(wait):
		w.t.Fatalf("the shell did not leave:\n%s", w.screen.text())
	}
}

func (w *world) stays() {
	w.t.Helper()
	select {
	case err := <-w.done:
		w.t.Fatalf("the shell left: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestShell(t *testing.T) {
	t.Run("the answer shows as it arrives", func(t *testing.T) {
		w := start(t)
		w.type_("hola\r")
		w.gets("hola")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.User, ID: "u", Text: "hola"},
			chat.Event{Type: chat.Text, ID: "t", Delta: "Primera"})
		w.expect("Primera")
		w.happen(chat.Event{Type: chat.Text, ID: "t", Delta: " y segunda"})
		w.expect("Primera y segunda")
		w.happen(chat.Event{Type: chat.TurnEnded, Result: chat.Done})
		w.type_("\x03\x03")
		w.leaves()
	})

	t.Run("what is written while it works waits in view, in order", func(t *testing.T) {
		w := start(t)
		w.type_("uno\r")
		w.gets("uno")
		w.type_("dos\r")
		w.expect("│ dos")
		w.nothingSent()
		w.accept(nil)
		w.gets("dos")
		w.accept(nil)
		w.happen(chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.Queue, Queue: &chat.Pending{Steering: []string{"tres"}}})
		w.expect("│ tres")
	})

	t.Run("esc stops and gives the queue back to the box", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.Queue, Queue: &chat.Pending{Steering: []string{"del motor"}}})
		w.type_("enviando\r")
		w.gets("enviando")
		w.type_("esperando\r")
		w.expect("│ esperando")
		w.type_("\x1b")
		w.asked()
		w.accept(errors.New("se frenó antes"))
		w.engine.stopped <- chat.Pending{Steering: []string{"del motor"}}
		w.expect("> del motor")
		w.happen(chat.Event{Type: chat.Queue}, chat.Event{Type: chat.TurnEnded, Result: chat.Stopped})
		w.expect("Frenado.")
		w.nothingSent()
		w.type_("\r")
		w.gets("del motor\nenviando\nesperando")
		w.accept(nil)
		if strings.Contains(w.screen.text(), "se frenó antes") {
			t.Fatal("the message of a stop is not an error")
		}
	})

	t.Run("a dead engine is told by its kind", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted},
			chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Trouble: chat.TroubleCut, Text: "Pi se cayó"})
		w.expect("Se cortó la conexión o el motor")
		w.expect("Pi se cayó")
	})

	t.Run("a message that fails says why and comes back", func(t *testing.T) {
		w := start(t)
		w.type_("caro\r")
		w.gets("caro")
		w.accept(&chat.Problem{Trouble: chat.TroubleLimit, Err: errors.New("sin cupo")})
		w.expect("Límite de uso: sin cupo")
		w.type_("\r")
		w.gets("caro")
		w.accept(nil)
	})

	for name, early := range map[string]bool{"before": true, "after": false} {
		t.Run("a rejected message is told once, with its notice "+name+" Send returns", func(t *testing.T) {
			w := start(t)
			w.type_("caro\r")
			w.gets("caro")
			const why = "Pi rechazó el mensaje: sin cupo"
			notice := chat.Event{Type: chat.Notice, Level: "error", Trouble: chat.TroubleLimit, Text: why}
			if early {
				w.happen(notice)
				w.expect(why)
			}
			w.accept(&chat.Problem{Trouble: chat.TroubleLimit, Err: errors.New(why)})
			if !early {
				w.expect(why)
				w.happen(notice)
			}
			w.expect("volvió a la caja")
			if got := w.frame(); strings.Count(got, why) != 1 {
				t.Fatalf("frame:\n%s", got)
			}
		})
	}

	t.Run("a rejected change is told once", func(t *testing.T) {
		c := &catalog{engine: newEngine(), models: []chat.ModelInfo{{Provider: "beta", ID: "mediano"}},
			chosen: make(chan string, 10), refusal: make(chan error, 10)}
		w := startWith(t, c.engine, Config{Chat: c})
		const why = "Pi no aceptó el cambio: sin cupo"
		w.happen(chat.Event{Type: chat.Notice, Level: "error", Trouble: chat.TroubleLimit, Text: why})
		w.expect(why)
		w.type_("/model beta/mediano\r")
		w.type_("hola\r")
		c.chose(t, "beta/mediano", &chat.Problem{Trouble: chat.TroubleLimit, Err: errors.New(why)})
		w.expect("volvió a la caja")
		if got := w.frame(); strings.Count(got, why) != 1 {
			t.Fatalf("said again:\n%s", got)
		}
	})

	t.Run("a conversation that cannot be saved", func(t *testing.T) {
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted})
		w.expect("Trabajando")
		close(w.engine.records)
		w.expect("no se guarda")
		w.type_("otra\r")
		w.gets("otra")
		w.accept(errors.New("no pude guardar la charla: disco lleno"))
		w.expect("disco lleno")
		w.type_("\x03\x03\x03") // the message is back in the box: the first erases it
		w.leaves()
	})

	t.Run("ctrl+c warns once and leaves the second time", func(t *testing.T) {
		w := start(t)
		w.type_("\x03")
		w.expect("Ctrl+C otra vez")
		w.stays()
		w.type_("a")
		w.type_("\x03") // erases what is written
		w.type_("\x03")
		w.stays()
		w.type_("\x03")
		w.leaves()
	})

	t.Run("leaves even if the engine does not answer", func(t *testing.T) {
		w := start(t)
		w.type_("colgado\r")
		w.gets("colgado")
		w.type_("\x1b")
		w.asked()
		w.type_("\x03")
		w.type_("\x03")
		w.leaves()
	})
}

// tall makes the screen one the whole of the help is seen on.
func (w *world) tall() {
	w.screen.mu.Lock()
	defer w.screen.mu.Unlock()
	w.screen.cols, w.screen.rows = 100, 40
	if w.screen.shown != nil {
		w.screen.shown.Resize(100, 40)
	}
}
