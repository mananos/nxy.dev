package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/terminal"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// folderTrust is what was settled about loading what the folder brings.
type folderTrust struct {
	flag    *bool    // for Pi; nil leaves it to what Pi has decided
	skipped []string // what will not be loaded
	left    bool     // the person left the question: the shell does not open
	// trusted is a yes, of now or of before: "not now", no answer and no
	// terminal to ask on are not one
	trusted bool
}

// trustAnswer is what the person answered of a folder. Pi is what Pi had decided
// then: once it decides something else, that is what holds.
type trustAnswer struct {
	Trusted bool  `json:"trusted"`
	Pi      *bool `json:"pi,omitempty"`
}

// settleTrust sees if dir is trusted, and asks a person who can answer if nobody
// decided it, or again with again. level is how much color the question has.
func settleTrust(stdout, stderr io.Writer, said *words.Words, dir string, asks, again bool, level canvas.Level) (folderTrust, error) {
	user, err := platform.UserDir()
	if err != nil {
		return folderTrust{}, err
	}
	path := filepath.Join(user, "shell", "trust.json")
	brings := pi.Protected(dir)
	var decided *bool
	if trusted, ok := pi.Decided(dir); ok {
		decided = &trusted
	}
	saved, has := trustAnswers(path)[platform.FolderKey(dir)]
	has = has && (decided == nil || saved.Pi != nil && *saved.Pi == *decided)

	var out folderTrust
	var trusted bool
	switch {
	case asks && (again || !has && decided == nil):
		chosen, err := askTrust(stdout, said, dir, brings, level)
		if err != nil || chosen == shell.ChoseToLeave {
			return folderTrust{left: true}, err
		}
		trusted = chosen == trustYes
		out.flag = &trusted
		if chosen == trustYes || chosen == trustNo {
			if err := saveTrust(path, dir, trustAnswer{Trusted: trusted, Pi: decided}); err != nil {
				fmt.Fprintln(stderr, said.Say("shell.trust.unsaved", "cause", said.Error(err)))
			}
		}
	case has:
		trusted = saved.Trusted
		out.flag = &trusted
	case decided != nil:
		trusted = *decided
	}
	out.trusted = trusted
	if !trusted {
		out.skipped = brings
	}
	return out, nil
}

// The options of the question, in order. The last is for this time only, and it
// is the one it comes with.
const (
	trustYes = iota
	trustNo
	trustLater
)

// askTrust asks about dir on the terminal that stdout is, with as much color as
// level says, and returns what was chosen, as shell.Choose gives it.
func askTrust(stdout io.Writer, said *words.Words, dir string, brings []string, level canvas.Level) (chosen int, err error) {
	out, ok := stdout.(*os.File)
	if !ok {
		return shell.ChoseToLeave, terminal.ErrNotTerminal
	}
	term, err := terminal.Open(os.Stdin, out)
	if err != nil {
		return shell.ChoseToLeave, err
	}
	defer func() { err = errors.Join(err, term.Close()) }()
	// in raw mode Ctrl+C is a key; these come from outside
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	return shell.Choose(ctx, trustChoosing(term, said, dir, brings, level))
}

// trustChoosing is the question of the trust of dir on screen.
func trustChoosing(screen shell.Screen, said *words.Words, dir string, brings []string, level canvas.Level) shell.Choosing {
	yes, no := "shell.trust.yes", "shell.trust.no"
	if len(brings) == 0 {
		yes, no = "shell.trust.yes_later", "shell.trust.no_later"
	}
	return shell.Choosing{
		Screen: screen, Words: said, NoColor: level == canvas.NoColor, Color256: level == canvas.Color256,
		Text:    trustQuestion(said, dir, brings),
		Options: []string{said.Say(yes), said.Say(no), said.Say("shell.trust.later")},
		Marked:  trustLater, EscKeys: said.Say("shell.trust.keys"),
	}
}

// trustQuestion are the rows of what is asked, over the options.
func trustQuestion(said *words.Words, dir string, brings []string) [][]canvas.Cell {
	var out [][]canvas.Cell
	line := func(parts ...[]canvas.Cell) { out = append(out, slices.Concat(parts...)) }
	cells := canvas.Cells
	text := canvas.Style{Fg: canvas.Text}
	faint := canvas.Style{Fg: canvas.Faint}
	list := func(heading string, names []string) {
		line(cells(said.Say(heading), text))
		for _, name := range names {
			line(cells("· ", faint), cells(plainName(name), canvas.Style{Fg: canvas.Gold}))
		}
	}

	var code, other []string
	for _, name := range brings {
		if pi.RunsCode(name) {
			code = append(code, name)
		} else {
			other = append(other, name)
		}
	}
	line(cells(said.Say("shell.trust.question"), canvas.Style{Fg: canvas.Yellow, Bold: true}))
	line(cells(plainName(fromHome(dir)), canvas.Style{Fg: canvas.Secondary}))
	line()
	if len(code) > 0 {
		list("shell.trust.runs_code", code)
	} else {
		line(cells(said.Say("shell.trust.no_code"), text))
	}
	if len(other) > 0 {
		list("shell.trust.brings_also", other)
	}
	line()
	line(cells(said.Say("shell.trust.always_read"), faint))
	line(cells(said.Say("shell.trust.saved"), faint))
	return out
}

// fromHome is dir written from the home of the person, if it is in it.
func fromHome(dir string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return dir
	}
	rel, err := filepath.Rel(home, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return dir
	}
	if rel == "." {
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}

// plainName is a name of the disk without anything that would give the terminal
// an order, on one line.
func plainName(name string) string { return strings.ReplaceAll(render.Clean(name), "\n", " ") }

// trustNotice is what is said of what was not loaded; empty if all was.
func trustNotice(said *words.Words, t folderTrust) string {
	if len(t.skipped) == 0 {
		return ""
	}
	return said.Say("shell.trust.skipped", "names", plainName(strings.Join(t.skipped, ", ")))
}

// trustAnswers are the saved ones, by folder; a file that cannot be read has
// none.
func trustAnswers(path string) map[string]trustAnswer {
	out := map[string]trustAnswer{}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &out) != nil {
		return map[string]trustAnswer{}
	}
	return out
}

// saveTrust keeps the answer about dir, without losing what other shells save.
func saveTrust(path, dir string, answer trustAnswer) error {
	unlock, err := lockToSave(path)
	if err != nil {
		return err
	}
	defer unlock()
	answers := trustAnswers(path)
	answers[platform.FolderKey(dir)] = answer
	data, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(path, append(data, '\n'))
}

// lockToSave makes the folder of path and takes its lock, waiting a little for
// another shell that saves it.
func lockToSave(path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	lock, err := platform.TryLock(path + ".lock")
	for end := time.Now().Add(2 * time.Second); errors.Is(err, platform.ErrLocked) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
		lock, err = platform.TryLock(path + ".lock")
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = lock.Unlock() }, nil
}
