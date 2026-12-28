package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// offerWeb offers to install the search of the web on opening, once: asks is
// that there is a terminal, and on is shell.web. A no and a failure leave the
// shell to open without it; a failure is returned to be told in it too.
func offerWeb(stdin io.Reader, stdout io.Writer, said *words.Words, asks, on bool) (string, error) {
	installed, broken, _ := pi.WebState()
	answers := webAnswers()
	if !asks || !on || installed || answers.Offered() {
		return "", nil
	}
	k, err := shellTools()
	if err != nil {
		return "", nil // it is optional: the shell opens
	}
	state := said.Say("shell.check.web_missing")
	if broken {
		state = said.Say("shell.check.web_broken")
	}
	ask := addonQuestion(said, k, pi.Web, state, said.Say("shell.web.plan"))
	ask.question, ask.written = "shell.offer.web.question", "shell.offer.web.question_written"
	ask.yes, ask.no = "shell.offer.web.yes", "shell.offer.web.no"
	yes, err := chooseYes(stdin, stdout, said, ask)
	if err != nil {
		return "", err
	}
	// a mark that cannot be kept only means it is offered again
	_ = answers.MarkOffered()
	if !yes {
		fmt.Fprintln(stdout, said.Say("shell.offer.web.later"))
		return "", nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	fmt.Fprintln(stdout, said.Say("shell.web.installing", "version", pi.Web.Version))
	p := addonPackage(pi.Web)
	p.Again = broken
	_, err = k.Install(ctx, p)
	switch {
	case ctx.Err() != nil:
		return "", words.NewFault("shell.first.cancelled")
	case err != nil:
		failed := said.Say("shell.web.failed", "why", err)
		fmt.Fprintln(stdout, failed)
		return failed, nil
	}
	fmt.Fprintln(stdout, said.Say("shell.first.done"))
	return "", nil
}
