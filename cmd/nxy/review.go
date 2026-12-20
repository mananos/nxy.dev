package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/app"
)

// reviewUser is `nxy review show|status|escape`: what the user runs (/nxy:review).
func reviewUser(sub string, args []string, stdout, stderr io.Writer) int {
	opts, pos, flags := memArgs(args, "json")
	dir := memCwd(opts)
	h, st := newHooksStore()
	defer st.Close()
	ctx := context.Background()
	switch sub {
	case "assess":
		res, err := h.AssessReview(ctx, dir, optVal(opts, "feature"))
		if err != nil {
			fmt.Fprintf(stderr, "nxy review assess: %v\n", err)
			return 1
		}
		if flags["json"] {
			b, err := json.MarshalIndent(res, "", "  ")
			if err != nil {
				fmt.Fprintf(stderr, "nxy review assess: %v\n", err)
				return 1
			}
			fmt.Fprintln(stdout, string(b))
			return 0
		}
		fmt.Fprintf(stdout, "review: %s\nriesgo: %s\n", res.Tier, res.Risk)
		for _, r := range res.Reasons {
			fmt.Fprintf(stdout, "- %s: %s\n", r.Code, r.Why)
		}
		if res.ReviewDue {
			fmt.Fprintln(stdout, "review pendiente")
		} else {
			fmt.Fprintln(stdout, "sin review pendiente")
		}
		if res.Next != "" {
			fmt.Fprintf(stdout, "siguiente: %s\n", res.Next)
		}
	case "show":
		md, ok, err := h.ReviewShow(ctx, dir)
		if err != nil {
			fmt.Fprintf(stderr, "nxy review show: %v\n", err)
			return 1
		}
		if !ok {
			fmt.Fprintln(stdout, "todavía no hay review")
			return 0
		}
		fmt.Fprintln(stdout, strings.TrimRight(md, "\n"))
	case "status":
		stats, err := h.ReviewStatus(ctx, dir)
		if err != nil {
			fmt.Fprintf(stderr, "nxy review status: %v\n", err)
			return 1
		}
		if len(stats) == 0 {
			fmt.Fprintf(stdout, "no hubo actividad de review en los últimos %d días\n", app.ReviewStatsDays)
			return 0
		}
		fmt.Fprintf(stdout, "review por lente, últimos %d días\n", app.ReviewStatsDays)
		for _, s := range stats {
			fmt.Fprintf(stdout, "%s: %d elegidos, %d ignorados, %d escapes\n", s.Lens, s.Chosen, s.Ignored, s.Escapes)
		}
	case "escape":
		question := optVal(opts, "question")
		if len(pos) == 0 || question == "" {
			fmt.Fprintln(stderr, `uso: nxy review escape "<texto>" --question "<qué resuelve>" [--lens base]`)
			return 1
		}
		res, err := h.ReviewEscape(ctx, dir, strings.Join(pos, " "), question, optVal(opts, "lens"))
		if err != nil {
			fmt.Fprintf(stderr, "nxy review escape: %v\n", err)
			return 1
		}
		if res.Candidate {
			fmt.Fprintf(stdout, "anoté el escape de la feature %s: nxy lo pregunta como regla al cerrar la feature\n", res.FeatureID)
			return 0
		}
		fmt.Fprintf(stdout, "guardé el escape como la regla %s\n", res.Rule.Short)
		if res.Similar != nil {
			fmt.Fprintf(stdout, "parecida a %s: %s\n", res.Similar.Short, res.Similar.Text)
		}
	}
	return 0
}

// runReview is `nxy review save --feature <id> --lens <name>` and `nxy review refute --feature <id>`:
// the JSON of the reviewer or the refuter comes on stdin.
func runReview(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	const usage = "uso: nxy review save --feature <id> --lens <name> | nxy review refute --feature <id>  (JSON on stdin) | nxy review docs --feature <id> | nxy review lenses --feature <id> | nxy review assess [--json] [--feature <id>] | nxy review show | nxy review status | nxy review escape \"<text>\" --question \"<q>\" [--lens base]"
	if len(args) > 0 && (args[0] == "assess" || args[0] == "show" || args[0] == "status" || args[0] == "escape") {
		return reviewUser(args[0], args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "lenses" {
		return runReviewLenses(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "run" {
		fmt.Fprintln(stderr, "nxy review run no se corre desde la consola: se escribe en el chat como /nxy:review run \"qué buscabas\"; nxy te muestra los archivos y te pregunta antes de crear nada.")
		return 1
	}
	if len(args) == 0 || (args[0] != "save" && args[0] != "refute" && args[0] != "docs") {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	sub := args[0]
	fs := flag.NewFlagSet("review "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("feature", "", "feature id")
	lens := fs.String("lens", "", "lens name")
	if err := fs.Parse(args[1:]); err != nil {
		return 1
	}
	if *id == "" || (sub == "save" && *lens == "") {
		fmt.Fprintf(stderr, "nxy review %s: %s\n", sub, usage)
		return 1
	}
	h, st := newHooksStore()
	defer st.Close()
	ctx := context.Background()
	if sub == "docs" {
		text, err := h.DocsPacket(ctx, *id)
		if err != nil {
			fmt.Fprintf(stderr, "nxy review docs: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, text)
		return 0
	}
	if sub == "refute" {
		n, err := h.SaveRefute(ctx, *id, stdin)
		if err != nil {
			fmt.Fprintf(stderr, "nxy review refute: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "review refutación guardada (%d veredictos); reply with exactly this line, nothing else\n", n)
		return 0
	}
	res, err := h.SaveReview(ctx, *id, *lens, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "nxy review save: %v\n", err)
		return 1
	}
	if len(res.Problems) > 0 {
		for _, p := range res.Problems {
			fmt.Fprintln(stderr, p.String())
		}
		return 1
	}
	fmt.Fprintf(stdout, "review %s guardada (%d de %d); reply with exactly this line, nothing else\n", *lens, res.Saved, res.Total)
	return 0
}
