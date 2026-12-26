package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
}

// trustAnswer is what the person answered of a folder. Pi is what Pi had decided
// then: once it decides something else, that is what holds.
type trustAnswer struct {
	Trusted bool  `json:"trusted"`
	Pi      *bool `json:"pi,omitempty"`
}

// settleTrust sees if dir is trusted, and asks a person who can answer if nobody
// decided it, or again with again. level is how much color the question has.
func settleTrust(stdin io.Reader, stdout, stderr io.Writer, said *words.Words, dir string, asks, again bool, level canvas.Level) (folderTrust, error) {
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
		var cols, rows int // unknown
		if f, ok := stdout.(*os.File); ok {
			if c, r, err := terminal.SizeOf(f); err == nil {
				cols, rows = c, r
			}
		}
		answer := askTrust(stdin, stdout, said, dir, brings, level, cols, rows)
		trusted = answer == "s" || answer == "sí" || answer == "y" || answer == "yes"
		out.flag = &trusted
		if trusted || answer == "n" || answer == "no" {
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
	if !trusted {
		out.skipped = brings
	}
	return out, nil
}

// askTrust asks about dir, with as much color as level says and laid out for a
// window of cols by rows, 0 if unknown, and returns what was typed.
func askTrust(stdin io.Reader, stdout io.Writer, said *words.Words, dir string, brings []string, level canvas.Level, cols, rows int) string {
	if f, ok := stdout.(*os.File); ok && level != canvas.NoColor {
		done, colored := terminal.Colors(f)
		if !colored {
			level = canvas.NoColor
		}
		defer done()
	}
	writeRows(stdout, trustLayout(trustQuestion(said, dir, brings), level, cols, rows), level)
	answer, _ := bufio.NewReader(stdin).ReadString('\n') // no answer is no
	return strings.ToLower(strings.TrimSpace(answer))
}

// trustQuestion are the rows of the question, the last one where it is answered.
func trustQuestion(said *words.Words, dir string, brings []string) [][]canvas.Cell {
	var out [][]canvas.Cell
	line := func(parts ...[]canvas.Cell) { out = append(out, slices.Concat(parts...)) }
	cells := canvas.Cells
	text := canvas.Style{Fg: canvas.Text}
	second := canvas.Style{Fg: canvas.Secondary}
	faint := canvas.Style{Fg: canvas.Faint}
	key := canvas.Style{Fg: canvas.Text, Bold: true}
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
	line(cells(plainName(fromHome(dir)), second))
	line()
	if len(code) > 0 {
		list("shell.trust.runs_code", code)
	} else {
		line(cells(said.Say("shell.trust.no_code"), text))
	}
	if len(other) > 0 {
		list("shell.trust.brings_also", other)
	}
	yes, no := "shell.trust.yes", "shell.trust.no"
	if len(brings) == 0 {
		yes, no = "shell.trust.yes_later", "shell.trust.no_later"
	}
	line()
	yesKey, noKey, enterKey := said.Say("shell.trust.yes_key"), said.Say("shell.trust.no_key"), said.Say("shell.trust.enter_key")
	column := max(canvas.Width(yesKey), canvas.Width(noKey), canvas.Width(enterKey)) + 3
	option := func(name, what string, style canvas.Style) {
		line(cells(name+strings.Repeat(" ", column-canvas.Width(name)), key), cells(what, style))
	}
	option(yesKey, said.Say(yes), text)
	option(noKey, said.Say(no), text)
	option(enterKey, said.Say("shell.trust.enter"), second)
	line()
	line(cells(said.Say("shell.trust.always_read"), faint))
	line(cells(said.Say("shell.trust.saved"), faint))
	line()
	line(cells("› ", canvas.Style{Fg: canvas.Yellow}))
	return out
}

// trustMargin are the cells left of the question, and between it and the dog.
const trustMargin = 3

// trustLayout puts the brand with the question in a window of cols by rows, 0 if
// unknown: the dog at the left if there are colors and it is known to fit, or
// else the name alone over it, or nothing if that would hide part of what there
// is to read.
func trustLayout(question [][]canvas.Cell, level canvas.Level, cols, rows int) [][]canvas.Cell {
	named := slices.Concat(render.Logo(level == canvas.NoColor), [][]canvas.Cell{nil}, question)
	margin := canvas.Cells(strings.Repeat(" ", trustMargin), canvas.Style{})
	indented := func(lines [][]canvas.Cell) [][]canvas.Cell {
		out := [][]canvas.Cell{nil} // a blank row above
		for _, l := range lines {
			if len(l) > 0 {
				l = slices.Concat(margin, l)
			}
			out = append(out, l)
		}
		return out
	}

	if level != canvas.NoColor && cols > 0 && rows > 0 {
		dog := render.SmallDog()
		wide := cellsWide(dog[0])
		// short of the last column, where the terminal would wrap
		if trustMargin+wide+trustMargin+widestOf(named) < cols && 1+max(len(named), len(dog)) <= rows {
			last := len(named) - 1
			lines := slices.Clone(named[:last])
			for len(lines) < len(dog)-1 {
				lines = append(lines, nil)
			}
			lines = append(lines, named[last])
			blank := canvas.Cells(strings.Repeat(" ", wide), canvas.Style{})
			out := [][]canvas.Cell{nil}
			for i, l := range lines {
				side := blank
				if i < len(dog) {
					side = dog[i]
				}
				out = append(out, slices.Concat(margin, side, margin, l))
			}
			return out
		}
	}

	out := indented(named)
	tall := 0 // the rows it takes, with those the terminal wraps
	for _, l := range out {
		n := 1
		if cols > 0 {
			n = max(1, (cellsWide(l)+cols-1)/cols)
		}
		tall += n
	}
	if cols > 0 && trustMargin+widestOf(render.Logo(true)) >= cols || rows > 0 && tall > rows {
		return indented(question)
	}
	return out
}

func cellsWide(cells []canvas.Cell) int {
	n := 0
	for _, c := range cells {
		n += c.Width
	}
	return n
}

func widestOf(lines [][]canvas.Cell) int {
	n := 0
	for _, l := range lines {
		n = max(n, cellsWide(l))
	}
	return n
}

// writeRows writes lines, leaving the cursor after the last one.
func writeRows(w io.Writer, lines [][]canvas.Cell, level canvas.Level) {
	for i, l := range lines {
		if i > 0 {
			fmt.Fprintln(w)
		}
		if level != canvas.NoColor {
			text, _ := canvas.Draw(l, level)
			fmt.Fprint(w, text)
			continue
		}
		for _, c := range l { // not even bold
			fmt.Fprint(w, c.Text)
		}
	}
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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lock, err := platform.TryLock(path + ".lock")
	for end := time.Now().Add(2 * time.Second); errors.Is(err, platform.ErrLocked) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
		lock, err = platform.TryLock(path + ".lock")
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()
	answers := trustAnswers(path)
	answers[platform.FolderKey(dir)] = answer
	data, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(path, append(data, '\n'))
}
