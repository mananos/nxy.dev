package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// updateFlags is what nxy update was asked for.
type updateFlags struct {
	channel    string // empty keeps the saved one
	back, help bool
	// setup installs this program as the shell; noPath leaves the PATH alone there
	setup, noPath bool
}

// updateArgs reads the arguments of nxy update. lang is what --lang asks for,
// read wherever it is, and wrong the first thing that is not understood.
func updateArgs(args []string) (f updateFlags, lang string, wrong *words.Fault) {
	fail := func(fault *words.Fault) {
		if wrong == nil {
			wrong = fault
		}
	}
	for i := 0; i < len(args); i++ {
		option, value, has := strings.Cut(args[i], "=")
		var text *string
		switch option {
		case "--lang":
			text = &lang
		case "--channel":
			text = &f.channel
		case "--back":
			if !has {
				f.back = true
				continue
			}
		case "--setup":
			if !has {
				f.setup = true
				continue
			}
		case "--no-path":
			if !has {
				f.noPath = true
				continue
			}
		case "-h", "--help":
			f.help = true
			continue
		}
		switch {
		case text == nil:
			fail(words.NewFault("update.unknown", "option", args[i]))
		case has:
			*text = value
		case i+1 < len(args):
			i++
			*text = args[i]
		default:
			fail(words.NewFault("update.missing_value", "option", option))
		}
	}
	if f.channel != "" && f.channel != update.Stable && f.channel != update.Beta {
		fail(words.NewFault("update.bad_channel", "channel", f.channel))
	}
	if f.back && (f.channel != "" || f.setup) || f.noPath && !f.setup {
		fail(words.NewFault("update.usage"))
	}
	return f, lang, wrong
}

// runUpdate updates the installed shell, only when the person says so, or goes
// back to the previous version. The other copies of nxy are not updated by it.
func runUpdate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	f, lang, wrong := updateArgs(args)
	dir, _ := os.Getwd()
	said := words.New(shellLang(lang, dir, func() string { return platform.SystemLanguage(os.Getenv) }))
	if wrong != nil {
		if wrong.Key != "update.usage" {
			fmt.Fprintln(stderr, said.Error(wrong))
		}
		fmt.Fprintln(stderr, said.Say("update.usage"))
		return 1
	}
	if f.help {
		fmt.Fprintln(stdout, said.Say("update.usage"))
		return 0
	}
	if f.setup {
		if err := setupShell(f, stdout, said); err != nil {
			fmt.Fprintf(stderr, "nxy update: %s\n", said.Error(err))
			return 1
		}
		return 0
	}
	exe, err := os.Executable()
	shellDir, installed := update.At(exe)
	if err != nil || !installed {
		fmt.Fprintln(stderr, said.Say("update.install"))
		fmt.Fprintln(stderr, installLine(runtime.GOOS))
		return 1
	}
	if f.back {
		var s update.State
		if s, err = update.Back(shellDir); err == nil {
			fmt.Fprintln(stdout, said.Say("update.returned", "version", s.Current))
		}
	} else {
		err = offerUpdate(context.Background(), shellDir, f.channel, stdin, stdout, said)
	}
	if err != nil {
		fmt.Fprintf(stderr, "nxy update: %s\n", said.Error(err))
		return 1
	}
	return 0
}

// installLine installs the shell on that system.
func installLine(system string) string {
	if system == "windows" {
		return `powershell -c "irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1 | iex"`
	}
	return "curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh"
}

// offerUpdate shows what the channel has for the shell of dir and installs it if
// the person says yes. The channel asked for is saved then, or when there is
// nothing to download.
func offerUpdate(ctx context.Context, dir, asked string, stdin io.Reader, stdout io.Writer, said *words.Words) error {
	f, err := findUpdate(ctx, dir, asked)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, said.Say("update.current", "version", f.current, "channel", f.channel))
	if !f.offered {
		if asked != "" {
			if _, err := update.Choose(dir, asked, ""); err != nil {
				return err
			}
		}
		if f.noStable {
			fmt.Fprintln(stdout, said.Say("update.no_stable", "version", f.current))
		} else {
			fmt.Fprintln(stdout, said.Say("update.latest"))
		}
		return nil
	}

	fmt.Fprintln(stdout, said.Say("update.offer", "version", f.target.Version))
	for _, n := range f.notes {
		if n.Text == "" {
			fmt.Fprintln(stdout, said.Say("update.note.link", "version", n.Version, "link", n.Link))
			continue
		}
		fmt.Fprintln(stdout, said.Say("update.note", "version", n.Version))
		for line := range strings.Lines(n.Text) {
			fmt.Fprintf(stdout, "  %s\n", strings.TrimRight(line, "\n"))
		}
	}
	fmt.Fprintln(stdout, said.Say("update.question"))
	if !saidYes(stdin) {
		fmt.Fprintln(stdout, said.Say("update.declined"))
		return nil
	}
	if _, err := f.source.Install(ctx, dir, f.target, asked); err != nil {
		return err
	}
	fmt.Fprintln(stdout, said.Say("update.done", "version", f.target.Version))
	return nil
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

// updateFound is what the channel has for the installed shell.
type updateFound struct {
	current, channel string
	offered          bool // there is target to install
	noStable         bool // there is nothing: no stable one has a shell yet
	source           update.Source
	target           update.Release
	notes            []update.Note
}

// findUpdate asks what there is to install in the shell of dir, in the channel
// asked for, or else in the saved one. It changes nothing.
func findUpdate(ctx context.Context, dir, asked string) (updateFound, error) {
	state, err := update.ReadState(dir)
	if err != nil {
		return updateFound{}, err
	}
	channel := asked
	if channel == "" {
		channel = state.Channel
	}
	if channel == "" {
		channel = update.Stable
	}
	// the version in use did not start, and the launcher ran this one instead;
	// once another one is chosen, it is not the one in use any more
	failed := os.Getenv(update.FailedEnv)
	broken := failed != "" && (state.Current == "" || state.Current == failed)
	current := state.Current
	if broken || current == "" {
		current = version.Version
	}
	f := updateFound{current: current, channel: channel, source: update.FromEnv()}
	releases, err := f.source.Releases(ctx)
	if err != nil {
		return updateFound{}, err
	}
	// what was published by others gives no orders to the terminal
	for i := range releases {
		releases[i].Notes, releases[i].Page = render.Clean(releases[i].Notes), render.Clean(releases[i].Page)
	}
	target, found := update.Latest(releases, channel)
	// a lower one is offered only to leave a beta, or if stable is asked for
	lower := channel == update.Stable && (asked == update.Stable || !version.Stable(current))
	if !found || !broken && (target.Version == state.Current || version.Compare(target.Version, current) < 0 && !lower) {
		f.noStable = !found && channel == update.Stable && !version.Stable(current)
		return f, nil
	}
	f.offered, f.target = true, target
	f.notes = update.Notes(releases, current, target.Version, channel)
	if len(f.notes) == 0 { // it is not higher than the one in use
		f.notes = update.Notes([]update.Release{target}, "0.0.0-beta.0", target.Version, channel)
	}
	return f, nil
}

// shellUpdates is nxy update as the shell asks for it, for the installed shell
// in dir.
type shellUpdates struct {
	dir   string
	news  bool // it may look for a new version by itself
	words *words.Words
}

func (u shellUpdates) Newer(ctx context.Context) string {
	if !u.news {
		return ""
	}
	return update.FromEnv().News(ctx, u.dir, version.Version, time.Now())
}

// Offer is what the saved channel has: /update changes no channel.
func (u shellUpdates) Offer(ctx context.Context) (shell.Offer, error) {
	f, err := findUpdate(ctx, u.dir, "")
	if err != nil {
		return shell.Offer{}, err
	}
	o := shell.Offer{Current: f.current, Channel: f.channel, NoStable: f.noStable}
	if !f.offered {
		return o, nil
	}
	o.Version = f.target.Version
	for _, n := range f.notes {
		o.Notes = append(o.Notes, shell.Note(n))
	}
	o.Take = func(ctx context.Context) error {
		_, err := f.source.Install(ctx, u.dir, f.target, "")
		return err
	}
	return o, nil
}
