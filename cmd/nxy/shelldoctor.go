package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/brief"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
	"github.com/mananos/nxy.dev/v2/internal/terminal"
	"github.com/mananos/nxy.dev/v2/internal/tools"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// copyOut puts a text in the clipboard; the tests swap it.
var copyOut = terminal.CopyOut

// verdict of a check of nxy doctor.
type health int

const (
	healthy health = iota
	warned         // it works, but there is something to fix
	failing        // nxy shell does not work without it
	untold         // it cannot be told this way
)

// healthMarks are what goes before each check.
var healthMarks = [...]struct {
	mark  string
	color canvas.Color
}{{"✓", canvas.Good}, {"!", canvas.Warning}, {"×", canvas.Bad}, {"·", canvas.Faint}}

// checkup is what nxy doctor says of one thing.
type checkup struct {
	health   health
	name     string // key of the catalog
	detail   string
	shared   string // what is copied instead of detail, empty for the same
	fix      string // how it is fixed; empty with nothing to fix
	prose    bool   // fix is a sentence, and not a command, which is not split
	optional bool   // fix adds something the shell works without
}

// The smallest window the screens of the shell are made for.
const doctorCols, doctorRows = 80, 24

// toolWithin is how long a program has to say its version.
const toolWithin = 5 * time.Second

var toolVersion = regexp.MustCompile(`\d+(\.\d+)+`)

// runDoctor is nxy doctor: it looks at what the shell needs and says how to fix
// each thing. It changes nothing and uses no network. It fails only if something
// the shell cannot work without is missing.
func runDoctor(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	dir, _ := os.Getwd()
	said := words.New(shellLang("", dir, func() string { return platform.SystemLanguage(os.Getenv) }))
	copies := len(args) == 1 && args[0] == "--copy"
	if len(args) > 0 && !copies {
		if args[0] == "-h" || args[0] == "--help" {
			fmt.Fprintln(stdout, said.Say("shell.doctor.usage"))
			return 0
		}
		fmt.Fprintln(stderr, said.Say("shell.doctor.usage"))
		return 1
	}
	// colors and size are only those of a terminal
	out, isFile := stdout.(*os.File)
	isTerminal := isFile && terminal.Is(out)
	cols, rows, level, colored := 0, 0, canvas.NoColor, false
	if isTerminal {
		cols, rows, _ = terminal.SizeOf(out)
		level = shellColors(os.Getenv, runtime.GOOS)
		done, ok := terminal.Colors(out)
		defer done()
		colored = ok && level != canvas.NoColor
	}
	checks := []checkup{checkNxy(said)}
	found, _ := pi.Missing()
	checks = append(checks, checkNode(said, found), checkPi(said, found), checkSaved(said),
		checkSearch(said, dir), checkMemory(said), checkGit(said), checkTerminal(said, cols, rows, level))
	checks = append(checks, checkRtk(said), checkRg(said), checkCodegraph(said, dir))

	paint := func(text string, style canvas.Style) string {
		if !colored {
			return text
		}
		drawn, _ := canvas.Draw(canvas.Cells(text, style), level)
		return drawn
	}
	// without a terminal cols is 0: nothing is split
	say := func(text string, style canvas.Style) {
		for _, row := range doctorSplit(text, 2, cols) {
			fmt.Fprintln(stdout, "  "+paint(row, style))
		}
	}
	secondary := canvas.Style{Fg: canvas.Secondary}
	fmt.Fprintln(stdout)
	for _, line := range doctorLines(said, checks, cols, false, paint) {
		fmt.Fprintln(stdout, line)
	}
	fmt.Fprintln(stdout)
	verdict, unchanged := doctorVerdict(said, checks), said.Say("shell.doctor.unchanged")
	if bold := (canvas.Style{Bold: true}); len(doctorSplit(verdict+"  "+unchanged, 2, cols)) == 1 {
		fmt.Fprintf(stdout, "  %s  %s\n", paint(verdict, bold), paint(unchanged, secondary))
	} else {
		say(verdict, bold)
		say(unchanged, secondary)
	}
	code := 0
	if slices.ContainsFunc(checks, func(c checkup) bool { return c.health == failing }) {
		code = 1
	}
	if !copies {
		say(said.Say("shell.doctor.help"), secondary)
		return code
	}
	plain := func(text string, _ canvas.Style) string { return text }
	summary := append([]string{"nxy doctor · " + runtime.GOOS + "/" + runtime.GOARCH}, doctorLines(said, checks, 0, true, plain)...)
	summary = append(summary, verdict)
	var asked io.StringWriter
	if isTerminal {
		asked = out
	}
	if err := copyOut(strings.Join(summary, "\n")+"\n", asked); err != nil {
		fmt.Fprintf(stderr, "nxy doctor: %s\n", said.Say("shell.doctor.copy_failed", "why", said.Error(err)))
		return 1
	}
	say(said.Say("shell.doctor.copied"), canvas.Style{})
	return code
}

// doctorSplit cuts text between words in rows that fit after indent cells in
// width of them; 0 is no limit.
func doctorSplit(text string, indent, width int) []string {
	room := 1 << 20
	if width > 0 {
		room = max(width-indent, 20)
	}
	rows, _ := canvas.WrapGaps(canvas.Cells(text, canvas.Style{}), room, 0)
	out := make([]string, len(rows))
	for i, row := range rows {
		var said strings.Builder
		for _, cell := range row {
			said.WriteString(cell.Text)
		}
		out[i] = said.String()
	}
	return out
}

// doctorLines draws the checks in rows of width cells, 0 for no limit. shared is
// for what is copied.
func doctorLines(said *words.Words, checks []checkup, width int, shared bool, paint func(string, canvas.Style) string) []string {
	column := 0
	for _, c := range checks {
		column = max(column, canvas.Width(said.Say(c.name)))
	}
	indent := column + 5 // two spaces, the mark, one and one after the name
	var out []string
	for _, c := range checks {
		mark := healthMarks[c.health]
		name := said.Say(c.name)
		detail := c.detail
		if shared {
			detail = cmp.Or(c.shared, c.detail)
		}
		tint := canvas.Style{Fg: canvas.Secondary}
		if c.health == warned || c.health == failing {
			tint.Fg = canvas.Text
		}
		for i, text := range doctorSplit(detail, indent, width) {
			head := strings.Repeat(" ", indent)
			if i == 0 {
				head = "  " + paint(mark.mark, canvas.Style{Fg: mark.color}) + " " +
					paint(name, canvas.Style{Fg: canvas.Text, Bold: c.health != healthy}) + strings.Repeat(" ", column-canvas.Width(name)+1)
			}
			out = append(out, head+paint(text, tint))
		}
		if c.fix == "" {
			continue
		}
		label := said.Say("shell.doctor.fix")
		if c.optional {
			label = said.Say("shell.doctor.add")
		}
		limit := 0
		if c.prose {
			limit = width
		}
		for i, text := range doctorSplit(label+" "+c.fix, indent, limit) {
			head := ""
			if after, found := strings.CutPrefix(text, label); i == 0 && found {
				head, text = paint(label, canvas.Style{Fg: canvas.Faint}), after
			}
			out = append(out, strings.Repeat(" ", indent)+head+paint(text, canvas.Style{Fg: canvas.Gold}))
		}
	}
	return out
}

// doctorVerdict is the line that sums up the checks.
func doctorVerdict(said *words.Words, checks []checkup) string {
	warnings := 0
	for _, c := range checks {
		switch c.health {
		case failing:
			return said.Say("shell.doctor.broken")
		case warned:
			warnings++
		}
	}
	switch warnings {
	case 0:
		return said.Say("shell.doctor.all_good")
	case 1:
		return said.Say("shell.doctor.one_warning")
	}
	return said.Say("shell.doctor.warnings", "n", warnings)
}

// checkNxy compares this version with the last one the shell found, without
// asking for it.
func checkNxy(said *words.Words) checkup {
	c := checkup{name: "shell.doctor.name.nxy"}
	latest := ""
	if at, ok := installedShell(); ok {
		latest = update.Found(at)
	}
	switch {
	case latest == "":
		c.detail = said.Say("shell.doctor.nxy.unknown", "version", version.Version)
	case version.Compare(latest, version.Version) > 0:
		c.health, c.fix = warned, "nxy update"
		c.detail = said.Say("shell.doctor.nxy.old", "version", version.Version, "latest", latest)
	default:
		c.detail = said.Say("shell.doctor.nxy.last", "version", version.Version)
	}
	return c
}

// ownedVersion says v, and that it is of the copy of nxy if it is.
func ownedVersion(said *words.Words, v string, own bool) string {
	if own {
		return said.Say("shell.doctor.own", "version", v)
	}
	return v
}

const checkCommand = "nxy shell --check"

func checkNode(said *words.Words, found pi.Found) checkup {
	c := checkup{name: "shell.doctor.name.node"}
	n := found.Node
	v := toolVersion.FindString(n.Version)
	switch {
	case oldNode(found):
		c.health, c.fix = failing, checkCommand
		c.detail = said.Say("shell.doctor.old", "version", v)
	case n.Err != nil:
		c.health, c.fix = failing, checkCommand
		c.detail = said.Say("shell.doctor.missing")
	default:
		c.detail = ownedVersion(said, v, n.Own)
	}
	return c
}

func checkPi(said *words.Words, found pi.Found) checkup {
	c := checkup{name: "shell.doctor.name.pi"}
	p := found.Pi
	v := toolVersion.FindString(p.Version)
	switch {
	case p.Err != nil && os.Getenv("NXY_PI") != "":
		c.health, c.fix, c.prose = failing, said.Say("shell.doctor.fix.nxy_pi"), true
		c.detail = said.Say("shell.doctor.pi.named")
	case p.Err != nil && v != "":
		c.health, c.fix = failing, checkCommand
		c.detail = said.Say("shell.doctor.old", "version", v)
	case p.Err != nil:
		c.health, c.fix = failing, checkCommand
		c.detail = said.Say("shell.doctor.missing")
	case version.Compare(p.Version, pi.TestedVersion) < 0:
		c.health, c.fix = warned, checkCommand
		// only the copy of nxy is updated by --check
		if !p.Own {
			c.fix = "npm i -g " + pi.Package + "@" + pi.TestedVersion
		}
		c.detail = said.Say("shell.doctor.pi.older", "version", v, "tested", pi.TestedVersion)
	default:
		c.detail = ownedVersion(said, v, p.Own)
	}
	return c
}

// signedSaid says how provider was found; false if it cannot be told.
func signedSaid(said *words.Words, by pi.SignedBy, provider string) (string, bool) {
	switch by {
	case pi.SignedAccount:
		return said.Say("shell.doctor.provider.account", "provider", provider), true
	case pi.SignedKey:
		return said.Say("shell.doctor.provider.key", "provider", provider), true
	case pi.SignedEnv:
		return said.Say("shell.doctor.provider.env", "provider", provider), true
	}
	return "", false
}

// checkSaved says which providers have an account or a key. What is copied names
// only those Pi or nxy know: the others are named by the person.
func checkSaved(said *words.Words) checkup {
	c := checkup{name: "shell.doctor.name.provider"}
	var sure, shared []string
	unsure := ""
	for _, p := range pi.SavedProviders() {
		name := pi.ProviderName(p.ID)
		line, told := signedSaid(said, p.By, name)
		if !told {
			unsure = name
			continue
		}
		sure = append(sure, line)
		if !p.Known {
			line, _ = signedSaid(said, p.By, said.Say("shell.doctor.provider.other"))
		}
		if !slices.Contains(shared, line) {
			shared = append(shared, line)
		}
	}
	switch {
	case len(sure) > 0:
		c.detail, c.shared = strings.Join(sure, "; "), strings.Join(shared, "; ")
	case unsure != "":
		c.health, c.fix = warned, checkCommand
		c.detail = said.Say("shell.doctor.provider.unsure", "provider", unsure)
	default:
		c.health, c.fix, c.prose = failing, said.Say("shell.doctor.fix.provider"), true
		c.detail = said.Say("shell.doctor.missing")
	}
	return c
}

// checkSearch says whether the search of the web is there; whether it loads
// cannot be told without opening Pi.
func checkSearch(said *words.Words, dir string) checkup {
	c := checkup{name: "shell.doctor.name.web"}
	if !shellWeb(dir) {
		c.detail = said.Say("shell.doctor.web.off")
		return c
	}
	installed, broken, older := pi.WebState()
	switch {
	case older != "":
		c.health, c.detail = warned, said.Say("shell.doctor.web.old", "have", older, "version", pi.Web.Version)
	case installed:
		c.detail = said.Say("shell.doctor.web.installed")
		return c
	case broken:
		c.health, c.detail = warned, said.Say("shell.doctor.web.broken")
	default:
		c.health, c.detail = warned, said.Say("shell.doctor.web.missing")
	}
	c.fix = checkCommand
	return c
}

// checkMemory reads the database without writing; what it says of a failure
// names no path.
func checkMemory(said *words.Words) checkup {
	c := checkup{name: "shell.doctor.name.memory"}
	var state sqlite.MemoryState
	var exists bool
	path, err := platform.DBPath()
	if err == nil {
		state, exists, err = sqlite.Inspect(context.Background(), path)
	}
	switch {
	case errors.Is(err, sqlite.ErrSchemaNewer):
		c.health, c.detail, c.fix = warned, said.Error(brief.ErrNewer), "nxy update"
	case errors.Is(err, sqlite.ErrSchemaOlder):
		c.health, c.detail = warned, said.Error(brief.ErrOlder)
	case err != nil:
		c.health, c.detail = warned, said.Say("shell.doctor.memory.unread")
		c.fix, c.prose = said.Say("shell.doctor.fix.memory"), true
	case !exists:
		c.detail = said.Say("shell.doctor.memory.empty")
	default:
		size := said.Say("shell.doctor.size.kb", "n", (state.Bytes+1023)>>10)
		if state.Bytes >= 1<<20 {
			size = said.Say("shell.doctor.size.mb", "n", state.Bytes>>20)
		}
		c.detail = said.Say("shell.doctor.memory.read", "n", state.Saved, "size", size)
	}
	return c
}

func checkGit(said *words.Words) checkup {
	c := checkup{name: "shell.doctor.name.git", health: warned, fix: said.Say("shell.doctor.fix.git"), prose: true}
	git, err := exec.LookPath("git")
	if err != nil {
		c.detail = said.Say("shell.doctor.missing")
		return c
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolWithin)
	defer cancel()
	out, err := exec.CommandContext(ctx, git, "--version").Output()
	v := toolVersion.FindString(string(out))
	if err != nil || v == "" {
		c.detail = said.Say("shell.doctor.git.silent")
		return c
	}
	return checkup{name: c.name, detail: v}
}

// checkTerminal is of the size and the colors; cols is 0 without a terminal.
func checkTerminal(said *words.Words, cols, rows int, level canvas.Level) checkup {
	c := checkup{name: "shell.doctor.name.terminal"}
	if cols == 0 {
		c.health, c.detail = untold, said.Say("shell.doctor.terminal.none")
		return c
	}
	switch level {
	case canvas.Color256:
		c.detail = said.Say("shell.doctor.terminal.256", "cols", cols, "rows", rows)
	case canvas.NoColor:
		c.detail = said.Say("shell.doctor.terminal.plain", "cols", cols, "rows", rows)
	default:
		c.detail = said.Say("shell.doctor.terminal.full", "cols", cols, "rows", rows)
	}
	fix := ""
	switch {
	case level == canvas.NoColor && os.Getenv("NO_COLOR") != "":
		fix = said.Say("shell.doctor.fix.no_color")
	case level != canvas.TrueColor && runtime.GOOS == "windows":
		fix = said.Say("shell.doctor.fix.terminal.windows")
	case level != canvas.TrueColor:
		fix = said.Say("shell.doctor.fix.terminal")
	}
	if cols < doctorCols || rows < doctorRows {
		c.detail += "; " + said.Say("shell.doctor.terminal.small", "cols", doctorCols, "rows", doctorRows)
		fix = cmp.Or(fix, said.Say("shell.doctor.fix.small"))
		c.health = warned
	}
	if fix != "" {
		c.health, c.fix, c.prose = warned, fix, true
	}
	return c
}

// optionalCheck is the check of a program the shell works without: one that is
// missing is no warning.
func optionalCheck(said *words.Words, name, missing string, p optionalProgram) checkup {
	c := checkup{name: name, optional: true}
	v, ok := p.look()
	if !ok {
		c.health, c.detail, c.fix = untold, said.Say(missing), addCommand(p)
		return c
	}
	c.detail = cmp.Or(v, said.Say("shell.doctor.optional.there"))
	return c
}

func checkRtk(said *words.Words) checkup {
	return optionalCheck(said, "shell.doctor.name.rtk", "shell.doctor.optional.rtk", rtkProgram)
}

func checkRg(said *words.Words) checkup {
	return optionalCheck(said, "shell.doctor.name.ripgrep", "shell.doctor.optional.ripgrep", rgProgram)
}

// checkCodegraph also says when the project of dir has no index, without which
// codegraph is not used.
func checkCodegraph(said *words.Words, dir string) checkup {
	c := optionalCheck(said, "shell.doctor.name.codegraph", "shell.doctor.optional.codegraph", codegraphProgram)
	if c.fix == "" && !tools.HasIndex(dir, os.Getenv) {
		c.health, c.fix = untold, indexCommand
		c.detail = said.Say("shell.doctor.codegraph.no_index", "version", c.detail)
	}
	return c
}
