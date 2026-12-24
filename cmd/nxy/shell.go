package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/conversation"
	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/store/sessions"
	"github.com/mananos/nxy.dev/v2/internal/terminal"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const shellUsage = "uso: nxy shell [--continue | --resume [id]] [--model proveedor/modelo] [--effort nivel] [--no-ask]"

// runShell is the conversation in the terminal. It is not in the usage until the
// shell is complete. The terminal is the one of the process, not stdin.
func runShell(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	var f shellFlags
	flags := flag.NewFlagSet("shell", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.BoolVar(&f.noAsk, "no-ask", false, "las herramientas corren sin pedir permiso")
	flags.StringVar(&f.model, "model", "", "proveedor/modelo con el que abrir")
	flags.StringVar(&f.effort, "effort", "", "nivel de razonamiento con el que abrir")
	flags.BoolVar(&f.last, "continue", false, "sigue la última charla de la carpeta")
	flags.BoolVar(&f.resume, "resume", false, "sigue la charla del id que le sigue, o la que se elija")
	if err := flags.Parse(args); err != nil {
		return 1
	}
	// the id of --resume is optional, so it is not a value of the flag
	if f.resume && flags.NArg() > 0 {
		f.id = flags.Arg(0)
		if err := flags.Parse(flags.Args()[1:]); err != nil {
			return 1
		}
	}
	if flags.NArg() > 0 || f.last && f.resume {
		fmt.Fprintln(stderr, shellUsage)
		return 1
	}
	if err := converse(stdout, f); err != nil {
		if errors.Is(err, terminal.ErrNotTerminal) {
			err = errors.New("hace falta una terminal: ni la entrada ni la salida pueden ser una tubería o un archivo")
		}
		fmt.Fprintf(stderr, "nxy shell: %s\n", words.New("es").Error(err))
		return 1
	}
	return 0
}

// shellFlags is what the shell was opened with.
type shellFlags struct {
	model, effort string // empty leaves Pi's, or the saved one
	noAsk         bool
	last, resume  bool   // --continue and --resume
	id            string // of --resume; empty to choose from the list
}

// converse holds conversations until the person leaves.
func converse(stdout io.Writer, f shellFlags) error {
	out, ok := stdout.(*os.File)
	if !ok {
		return terminal.ErrNotTerminal
	}
	if err := terminal.Check(os.Stdin, out); err != nil {
		return err // before launching anything
	}
	user, err := platform.UserDir()
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	said := words.New("es")
	held := &shellSessions{
		store: sessions.New(filepath.Join(user, "sessions"), said), dir: dir, noAsk: f.noAsk, told: &pi.Told{}, words: said,
	}
	config := shell.Config{Words: said, NoAsk: f.noAsk, Sessions: held}
	var missing string // the model asked for, if it cannot be used
	if f.last {
		entries, err := held.List()
		if err != nil {
			return err
		}
		if f.id, ok = shell.Latest(entries); !ok {
			return errors.New("no hay charlas guardadas en esta carpeta")
		}
	}
	if f.id != "" {
		config.Resumed = true
		missing, err = held.resume(f.id, f.model, f.effort)
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("no hay ninguna charla %s en esta carpeta", f.id)
		}
	} else if f.resume {
		config.Pick = true
		held.model, held.effort = f.model, f.effort // of the one chosen
		// and of the new one, if none is
		missing, err = held.start(f.model, f.effort)
	} else {
		missing, err = held.start(f.model, f.effort)
	}
	if err != nil {
		return err
	}
	config.Chat, config.ID = held.live, held.id
	config.Choose, config.Asked = missing != "", missing
	// the terminal is restored when it returns
	ran := showShell(out, config)
	id, closed := held.end()
	if id != "" {
		fmt.Fprintf(stdout, "Para retomar esta charla, desde esta carpeta: nxy shell --resume %s\n", id)
	}
	return errors.Join(ran, closed)
}

func showShell(out *os.File, config shell.Config) (err error) {
	term, err := terminal.Open(os.Stdin, out)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, term.Close()) }()
	// in raw mode Ctrl+C is a key; these come from outside
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	config.Screen, config.NoColor = term, os.Getenv("NO_COLOR") != ""
	return shell.Run(ctx, config)
}

// shellSessions are the saved sessions of the folder, and the one going on.
type shellSessions struct {
	store *sessions.Store
	dir   string
	noAsk bool
	told  *pi.Told // said once while the shell is open
	words *words.Words

	mu            sync.Mutex // held while the one going on changes
	model, effort string     // asked for the next one resumed
	live          *conversation.Live
	id            string
	fresh         bool // started here: not kept if it has no messages
	ended         bool
}

// config is what the session id is started or resumed with.
func (s *shellSessions) config(id, model, effort string, missing *string) conversation.Config {
	return conversation.Config{
		Store:  sessionDisk{s.store},
		Header: session.Header{ID: id, Dir: s.dir, Engine: "pi"},
		Launch: launchPi(s.noAsk, s.told, s.words, missing),
		Model:  model,
		Effort: effort,
	}
}

// start goes on with a new conversation. missing is the model asked for, if it
// cannot be used.
func (s *shellSessions) start(model, effort string) (missing string, err error) {
	id := sessionID()
	live, err := conversation.Start(s.config(id, model, effort, &missing))
	if err != nil {
		return "", err
	}
	s.live, s.id, s.fresh = live, id, true
	return missing, nil
}

// resume goes on with a saved one, like start.
func (s *shellSessions) resume(id, model, effort string) (missing string, err error) {
	live, err := conversation.Resume(s.config(id, model, effort, &missing))
	if err != nil {
		return "", err
	}
	s.live, s.id, s.fresh = live, id, false
	return missing, nil
}

func (s *shellSessions) List() ([]session.Entry, error) { return s.store.List(s.dir) }

// Switch resumes a session and then closes the one that was going on.
func (s *shellSessions) Switch(id string) (shell.Opened, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return shell.Opened{}, errors.New("la shell ya se cerró") // nobody waits for it
	}
	left, leftID, fresh := s.live, s.id, s.fresh
	missing, err := s.resume(id, s.model, s.effort)
	if err != nil {
		return shell.Opened{}, err
	}
	s.model, s.effort = "", ""
	_, warning := s.close(left, leftID, fresh)
	return shell.Opened{ID: id, Chat: s.live, Missing: missing != "", Asked: missing, Warning: warning}, nil
}

// close ends a conversation and reports whether it is kept: one started here is
// not left for the list without messages.
func (s *shellSessions) close(live *conversation.Live, id string, fresh bool) (kept bool, err error) {
	err = live.Close()
	said, _ := live.Snapshot()
	if err == nil && fresh && !slices.ContainsFunc(said.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser }) {
		return false, s.store.Delete(s.dir, id)
	}
	return true, err
}

// end closes the one going on, waiting for a switch under way, and returns its id
// if it can be resumed.
func (s *shellSessions) end() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	kept, err := s.close(s.live, s.id, s.fresh)
	if !kept {
		return "", err
	}
	return s.id, err
}

// launchPi starts Pi and sees that it can be talked to: with its permissions and
// with some provider. A model that cannot be used leaves it open, without taking
// messages, and is named in missing.
func launchPi(noAsk bool, told *pi.Told, said *words.Words, missing *string) conversation.Launch {
	return func(o conversation.Options) (conversation.Engine, error) {
		s, err := pi.Open(pi.Options{Dir: o.Dir, Model: o.Model, Effort: o.Effort, Session: o.Session, NoAsk: noAsk, Told: told, Words: said})
		if err != nil {
			return nil, err
		}
		err = s.Ready()
		if errors.Is(err, pi.ErrNoModel) {
			*missing, err = o.Model, nil
		}
		if err == nil {
			err = s.Preflight()
		}
		if err != nil {
			return nil, errors.Join(err, s.Close())
		}
		return s, nil
	}
}

// sessionID is new and sorts by when it was made.
func sessionID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b) // it does not fail
	return fmt.Sprintf("%s-%x", time.Now().UTC().Format("20060102-150405"), b)
}

// sessionDisk is the saved sessions as the conversation asks for them.
type sessionDisk struct{ store *sessions.Store }

func (d sessionDisk) Create(h session.Header) (conversation.Log, error) {
	l, err := d.store.Create(h)
	if err != nil {
		return nil, err
	}
	return l, nil
}

func (d sessionDisk) Open(dir, id string) (conversation.Log, session.Replayed, error) {
	l, r, err := d.store.Open(dir, id)
	if err != nil {
		return nil, r, err
	}
	return l, r, nil
}
