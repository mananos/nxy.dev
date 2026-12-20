package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/host/claudecode"
)

// lensesTimeout stays under the 10 minute maximum of a host Bash call, like acceptTimeout.
const lensesTimeout = 9*time.Minute + 30*time.Second

// runReviewLenses is `nxy review lenses --feature <id>`: Ctrl+C and SIGTERM cancel the run and kill
// every child claude.
func runReviewLenses(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return reviewLenses(ctx, args, stdout, stderr)
}

// reviewLenses runs the pending lenses of a feature with claude -p, in parallel, saves each as it
// ends, then prints what became of every lens and the next step.
func reviewLenses(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review lenses", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("feature", "", "feature id")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *id == "" {
		fmt.Fprintln(stderr, "nxy review lenses: --feature is required")
		return 1
	}
	h, st := newHooksStore()
	defer st.Close()
	ctx, cancel := context.WithTimeout(ctx, lensesTimeout)
	defer cancel()
	res, err := h.RunLenses(ctx, *id)
	if err != nil {
		fmt.Fprintf(stderr, "nxy review lenses: %v\n", err)
		return 1
	}
	if res.Warning != "" {
		fmt.Fprintf(stdout, "aviso: %s\n", res.Warning)
	}
	if res.Engine != domain.EngineClaudeP {
		fmt.Fprintf(stdout, "review.engine es %s: no corrí nada, las lentes las revisa el agente nxy:reviewer\n", res.Engine)
		return 0
	}
	for _, o := range res.Outcomes {
		switch {
		case o.Saved:
			fmt.Fprintf(stdout, "lente %s: guardada\n", o.Lens)
		case o.Fallback != "":
			fmt.Fprintf(stdout, "lente %s: la revisa el agente nxy:reviewer (%s)\n", o.Lens, o.Fallback)
		case o.NoQuota:
			fmt.Fprintf(stdout, "lente %s: sin cuota (%s)\n", o.Lens, o.Msg)
		default:
			fmt.Fprintf(stdout, "lente %s: pendiente\n", o.Lens)
		}
	}
	fmt.Fprintf(stdout, "review: %d de %d lentes guardadas\n", res.Saved, res.Total)
	if ctx.Err() != nil {
		fmt.Fprintln(stdout, "se cortó antes de terminar: repetí el comando y corre sólo las lentes que faltan")
		return 1
	}
	f, err := h.ClaimNext(context.Background(), *id)
	if err != nil {
		fmt.Fprintf(stderr, "nxy review lenses: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, claudecode.InstructionFor(f, "", exePath()))
	return 0
}
