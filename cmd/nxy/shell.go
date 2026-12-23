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
)

// runShell is the conversation in the terminal. It is not in the usage until the
// shell is complete. The terminal is the one of the process, not stdin.
func runShell(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("shell", flag.ContinueOnError)
	flags.SetOutput(stderr)
	noAsk := flags.Bool("no-ask", false, "las herramientas corren sin pedir permiso")
	model := flags.String("model", "", "proveedor/modelo con el que abrir")
	effort := flags.String("effort", "", "nivel de razonamiento con el que abrir")
	if err := flags.Parse(args); err != nil {
		return 1
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(stderr, "uso: nxy shell [--model proveedor/modelo] [--effort nivel] [--no-ask]")
		return 1
	}
	if err := converse(stdout, shellFlags{*model, *effort, *noAsk}); err != nil {
		if errors.Is(err, terminal.ErrNotTerminal) {
			err = errors.New("hace falta una terminal: ni la entrada ni la salida pueden ser una tubería o un archivo")
		}
		fmt.Fprintf(stderr, "nxy shell: %v\n", err)
		return 1
	}
	return 0
}

// shellFlags is what the shell was opened with.
type shellFlags struct {
	model, effort string // empty leaves Pi's
	noAsk         bool
}

// converse holds a new conversation until the person leaves it.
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
	store := sessions.New(filepath.Join(user, "sessions"))
	id := sessionID()
	var missing bool // the model asked for cannot be used: another one is chosen
	live, err := conversation.Start(conversation.Config{
		Store:  sessionDisk{store},
		Header: session.Header{ID: id, Dir: dir, Engine: "pi"},
		Launch: launchPi(f.noAsk, &missing),
		Model:  f.model,
		Effort: f.effort,
	})
	if err != nil {
		return err
	}
	// the terminal is restored when it returns
	ran := showShell(out, live, shell.Config{NoAsk: f.noAsk, Choose: missing})
	closed := live.Close()
	// a conversation without messages is not left for the list
	said, _ := live.Snapshot()
	if closed == nil && !slices.ContainsFunc(said.Items, func(it chat.Item) bool { return it.Kind == chat.KindUser }) {
		closed = store.Delete(dir, id)
	}
	return errors.Join(ran, closed)
}

func showShell(out *os.File, live *conversation.Live, config shell.Config) (err error) {
	term, err := terminal.Open(os.Stdin, out)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, term.Close()) }()
	// in raw mode Ctrl+C is a key; these come from outside
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	config.Screen, config.Chat, config.NoColor = term, live, os.Getenv("NO_COLOR") != ""
	return shell.Run(ctx, config)
}

// launchPi starts Pi and sees that it can be talked to: with its permissions and
// with some provider. A model that cannot be used leaves it open, without taking
// messages, and is told in missing.
func launchPi(noAsk bool, missing *bool) conversation.Launch {
	return func(o conversation.Options) (conversation.Engine, error) {
		s, err := pi.Open(pi.Options{Dir: o.Dir, Model: o.Model, Effort: o.Effort, Session: o.Session, NoAsk: noAsk})
		if err != nil {
			return nil, err
		}
		err = s.Ready()
		if errors.Is(err, pi.ErrNoModel) {
			*missing, err = true, nil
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
