package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/terminal"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// errLeft is that the person left a question with Ctrl+C: nothing more is done
// nor said.
var errLeft = errors.New("")

// yesNo is a yes or no asked before the chat, and what is to be known to answer
// it.
type yesNo struct {
	question, yes, no string   // keys of the catalog
	written           string   // key of the question that is answered by typing
	shown             []string // already written: only the screen says it again
	detail            []string
}

// The options of a yesNo, in order. It comes with the no.
const (
	choseYes = iota
	choseNo
)

// chooseYes asks and says if the answer was yes. On a terminal it is chosen;
// with the input by a pipe, or a terminal that cannot be taken, a yes is read as
// it is typed.
func chooseYes(stdin io.Reader, stdout io.Writer, said *words.Words, ask yesNo) (yes bool, err error) {
	// stdin comes wrapped: the terminal is the file of the process
	if out, ok := stdout.(*os.File); ok {
		if term, err := terminal.Open(os.Stdin, out); err == nil {
			return chooseOn(term, said, ask)
		}
	}
	for _, line := range ask.detail {
		fmt.Fprintln(stdout, line)
	}
	fmt.Fprintln(stdout, said.Say(ask.written))
	return saidYes(stdin), nil
}

// chooseOn asks on term, which it closes.
func chooseOn(term *terminal.Terminal, said *words.Words, ask yesNo) (yes bool, err error) {
	defer func() { err = errors.Join(err, term.Close()) }()
	// in raw mode Ctrl+C is a key; these come from outside
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	chosen, err := shell.Choose(ctx, ask.choosing(term, said, shellColors(os.Getenv, runtime.GOOS)))
	if err == nil && chosen == shell.ChoseToLeave {
		err = errLeft
	}
	return err == nil && chosen == choseYes, err
}

// choosing is the question on screen.
func (a yesNo) choosing(screen shell.Screen, said *words.Words, level canvas.Level) shell.Choosing {
	text := [][]canvas.Cell{canvas.Cells(said.Say(a.question), canvas.Style{Fg: canvas.Yellow, Bold: true}), nil}
	for _, line := range slices.Concat(a.shown, a.detail) {
		for _, row := range strings.Split(render.Clean(line), "\n") {
			text = append(text, canvas.Cells(row, canvas.Style{Fg: canvas.Text}))
		}
	}
	return shell.Choosing{
		Screen: screen, Words: said, NoColor: level == canvas.NoColor, Color256: level == canvas.Color256,
		Text:    text,
		Options: []string{said.Say(a.yes), said.Say(a.no)},
		Marked:  choseNo, EscKeys: said.Say("shell.choose.keys"),
	}
}

// saidYes reads an answer: only s, sí, y or yes accept.
func saidYes(stdin io.Reader) bool {
	answer, _ := bufio.NewReader(stdin).ReadString('\n') // no answer is no
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "s", "sí", "y", "yes":
		return true
	}
	return false
}
