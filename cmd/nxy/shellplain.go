package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// errSaid is of a failure that was already written.
var errSaid = errors.New("")

// plainShell is what nxy shell does without a terminal: one message that comes
// on the input, and only its reply on the output.
type plainShell struct {
	message        string
	stdout, stderr io.Writer
	ctx            context.Context // done with a Ctrl+C
}

// readPlain reads the message, before anything is launched, and from then on
// takes a Ctrl+C. The function it returns lets go of it.
func readPlain(in io.Reader, stdout, stderr io.Writer, f shellFlags) (*plainShell, func(), error) {
	if f.resume && f.id == "" {
		return nil, nil, words.NewFault("shell.plain.resume_id")
	}
	b, err := io.ReadAll(in)
	if err != nil {
		return nil, nil, words.NewFault("shell.plain.unread").Because(err)
	}
	message := strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if strings.TrimSpace(message) == "" {
		return nil, nil, words.NewFault("shell.plain.no_message")
	}
	// only now: while it reads, a Ctrl+C has to end the program
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	return &plainShell{message: message, stdout: stdout, stderr: stderr, ctx: ctx}, cancel, nil
}

// talk sends the message to the conversation started, and closes it.
func (p *plainShell) talk(held *shellSessions, lack lacking, resumed bool, said *words.Words) error {
	var failed error
	if note := memoryNotice(said, lack.memory); note != "" {
		fmt.Fprintln(p.stderr, note)
	}
	switch {
	case lack.provider:
		failed = words.NewFault("shell.plain.no_provider")
	case lack.model != "":
		failed = words.NewFault("shell.plain.no_model", "model", lack.model)
	default:
		c := shell.PlainConfig{Chat: held.live, Words: said, Out: p.stdout, Errors: p.stderr, Resumed: resumed}
		if shell.RunPlain(p.ctx, c, p.message) != nil {
			failed = errSaid
		}
	}
	id, closed := held.end()
	if id != "" {
		fmt.Fprintln(p.stderr, said.Say("shell.open.resume_with", "id", id))
	}
	if errors.Is(failed, errSaid) {
		return cmp.Or(closed, failed)
	}
	return errors.Join(failed, closed)
}
