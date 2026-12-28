package filter

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Risk is what a command may do that the person may have to be asked about.
// Like Harm, it reads the command as it is written: what a script or a program
// does by itself is not seen.
type Risk struct {
	Harm       HarmKind // what it destroys, as Harm tells it
	Forced     bool     // a forced git push
	Publishes  bool     // a package is published
	Downloaded bool     // runs what was downloaded from the internet
	Pushes     bool     // git push or rebase, or a pull request opened or merged
	Rebases    bool     // of those, git rebase
	Requests   bool     // of those, a pull request
	Unclear    bool     // what it runs cannot be understood
	Global     bool     // installs for the whole machine or the person
	Unplaced   bool     // writes somewhere that cannot be told
	Server     bool     // changes a server or production, or deletes there
	Writes     []string // the absolute paths it writes to, existing or not
	// Scripts are the files it runs, existing or not: all the ones it may be.
	Scripts []Script
	Unseen  bool // it runs a file that cannot be told
	// Installs are the package.json whose install scripts it runs.
	Installs []string
	// Assigned are the NAME=value given to make or just, and Params what follows
	// the recipe of just.
	Assigned, Params []string
}

// Risks is what command may do, run by bash in dir, which is absolute. exists is
// the one of Harm.
func Risks(command, dir string, exists func(path string) (found, folder bool)) Risk {
	return risksIn(command, inBash, dir, exists)
}

var (
	blockComment = regexp.MustCompile(`(?s)<#.*?#>`)
	// what of a line of cmd is before the command it runs
	cmdPrefix = regexp.MustCompile(`(?im)^[ \t]*@|^[ \t]*if[ \t]+(/i[ \t]+)?(not[ \t]+)?(exist|defined|errorlevel)[ \t]+("[^"\n]*"|\S+)[ \t]+`)
	cmdDo     = regexp.MustCompile(`(?i)\)[ \t]+do[ \t]+`)
)

// RisksOfFile is Risks of the text of a script, read as what runs the file at
// that path: PowerShell, cmd or else bash. Of the first two not all is seen.
func RisksOfFile(path, content, dir string, exists func(path string) (found, folder bool)) Risk {
	sh := inBash
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ps1":
		sh, content = inPowerShell, blockComment.ReplaceAllString(content, "")
	case ".bat", ".cmd":
		sh, content = inCmd, cmdDo.ReplaceAllString(cmdPrefix.ReplaceAllString(content, ""), ")\n")
	}
	return risksIn(content, sh, dir, exists)
}

func risksIn(command string, sh dialect, dir string, exists func(path string) (found, folder bool)) (res Risk) {
	h := &harmer{exists: exists}
	defer func() {
		if recover() != nil {
			res = h.risk
			res.Harm, res.Unclear = Overwrites, true // what cannot be read is asked about
		}
	}()
	harm := h.script(command, sh, place{dirs: []string{filepath.Clean(dir)}})
	if (harm == "" || harm == Unknown) && h.client && h.sql {
		harm = Deletes
	}
	res = h.risk
	res.Harm = harm
	res.Unclear = res.Unclear || harm == Unknown
	return res
}

// context is what surrounds the command being read.
type context struct {
	piped  bool      // what comes through a pipe was downloaded
	subbed bool      // one of its substitutions downloads
	feeds  []int     // the words that come before each <( ) that downloads
	procs  []int     // the same of every <( )
	input  *harmWord // the file its input comes from
}

var (
	pythons = regexp.MustCompile(`^(python|py)[0-9.]*$`)
	// scriptFlags are the options of each interpreter that take the program.
	scriptFlags = map[string]string{"python": "c", "node": "ep", "perl": "eE", "ruby": "e", "php": "r"}
)

var fetchers = []string{"curl", "wget", "irm", "iwr", "invoke-restmethod", "invoke-webrequest", "start-bitstransfer"}

// aside reads what Harm does not look into: only its risks are kept.
func (h *harmer) aside(read func()) {
	client, sql := h.client, h.sql
	read()
	h.client, h.sql = client, sql
}

// fetches reports whether one of the commands, or of what they substitute,
// downloads.
func fetches(list []*harmCommand) bool {
	return slices.ContainsFunc(list, func(c *harmCommand) bool {
		words := unwrap(c.words)
		return len(words) > 0 && slices.Contains(fetchers, commandName(words[0].text)) || slices.ContainsFunc(c.subs, fetches)
	})
}

// surroundings tells what was downloaded around c. earlier reports whether
// something before it downloads, for what a group writes to a pipe.
func surroundings(c *harmCommand, earlier bool) context {
	var around context
	around.subbed = slices.ContainsFunc(c.subs, fetches)
	for _, p := range c.procs {
		around.procs = append(around.procs, p.at)
		if p.sub < len(c.subs) && fetches(c.subs[p.sub]) {
			around.feeds = append(around.feeds, p.at)
		}
	}
	for from := c.from; from != nil; from = from.from {
		if fetches([]*harmCommand{from}) || earlier && len(unwrap(from.words)) == 0 {
			around.piped = true
		}
	}
	return around
}

// write notes a destination.
func (h *harmer) write(w harmWord, where place) {
	if h.away > 0 {
		return
	}
	switch t := strings.ToLower(w.text); {
	case t == "" || t == "-" || t == "$null" || t == "nul" || t == "/dev/null" || t == "/dev/tty" || strings.HasPrefix(t, "/dev/std") || strings.HasPrefix(t, "/dev/fd/"):
		return
	}
	if rest, ok := fromHome(w.text); ok {
		if home, err := os.UserHomeDir(); err == nil && !strings.ContainsAny(rest, "$`%") {
			h.risk.Writes = append(h.risk.Writes, filepath.Join(home, rest))
			return
		}
	}
	// of a pattern, the folder that is written before it
	if w.open && !strings.ContainsAny(w.text, "$`%~") {
		if i := strings.IndexAny(w.text, "*?[{"); i >= 0 {
			dir := w.text[:strings.LastIndexAny(w.text[:i], `/\`)+1]
			if dir == "" {
				dir = "."
			}
			w = harmWord{text: dir}
		}
	}
	paths, ok := h.paths(w, where)
	if !ok {
		h.risk.Unplaced = true
		return
	}
	h.risk.Writes = append(h.risk.Writes, paths...)
}

// fromHome is what follows the home folder in a path that starts with it.
func fromHome(p string) (string, bool) {
	for _, home := range []string{"~", "$HOME", "${HOME}", "$env:USERPROFILE", "%USERPROFILE%"} {
		if rest, ok := strings.CutPrefix(p, home); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
			return rest, true
		}
	}
	return "", false
}

// download notes a file that is downloaded, to tell whether it is run later.
func (h *harmer) download(w harmWord, where place) {
	if w.text == "" || w.text == "-" || w.text == "/dev/null" {
		return
	}
	h.downloads = append(h.downloads, w.text)
	if paths, ok := h.paths(w, where); ok {
		h.downloads = append(h.downloads, paths...)
	}
}

// downloadedFile reports whether the word names a file that was downloaded.
func (h *harmer) downloadedFile(w harmWord, where place) bool {
	names := []string{w.text}
	if paths, ok := h.paths(w, where); ok {
		names = append(names, paths...)
	}
	return slices.ContainsFunc(names, func(n string) bool {
		return slices.ContainsFunc(h.downloads, func(d string) bool { return strings.EqualFold(n, d) })
	})
}

// fromData reports whether the word is what a variable or a substitution leaves.
func fromData(w harmWord) bool {
	return w.open && (strings.HasPrefix(w.text, "$") || strings.HasPrefix(w.text, "`") || strings.HasPrefix(w.text, "%"))
}

// note reads the risks of one command, already unwrapped. It runs before the
// harm is looked for, and leaves where as it is. It returns the harm of what the
// command is told to run.
func (h *harmer) note(words []harmWord, stdin string, sh dialect, where place, around context, offset int, called bool) (wrapped HarmKind) {
	first := words[0]
	name, args := commandName(first.text), words[1:]

	if sh == inPowerShell && strings.HasPrefix(first.text, "$") && first.text != "$()" {
		// an assignment: what is assigned may be a command
		var value []harmWord
		if _, v, ok := strings.Cut(first.text, "="); ok {
			value = append([]harmWord{{v, first.open}}, args...)
		} else if len(args) > 0 && (args[0].text == "=" || args[0].text == "+=") {
			value = args[1:]
		} else if called {
			h.risk.Unclear = true
		}
		if len(value) > 0 && value[0].text != "" {
			h.aside(func() { h.run(value, stdin, sh, &where) })
		}
		return ""
	}
	if _, home := fromHome(first.text); first.open && !home && first.text != "*" && strings.ContainsAny(first.text, "$`%*?{") {
		h.risk.Unclear = true
	}
	if first.open && around.subbed && (strings.HasPrefix(first.text, "$(") || strings.HasPrefix(first.text, "`")) {
		h.risk.Downloaded = true
	}
	if (sh != inBash || strings.ContainsAny(first.text, `/\`)) && h.downloadedFile(first, where) {
		h.risk.Downloaded = true
	}
	if slices.Contains(fetchers, name) {
		h.fetched++
	}

	switch {
	case slices.Contains(shells, name):
		h.interpreter("c", "", args, stdin, where, around, offset)
	case pythons.MatchString(name):
		h.interpreter(scriptFlags["python"], "m", args, stdin, where, around, offset)
	case scriptFlags[name] != "":
		h.interpreter(scriptFlags[name], "", args, stdin, where, around, offset)
	}
	switch name {
	case "source", ".":
		h.interpreter("", "", args, stdin, where, around, offset)
	case "eval":
		if around.subbed && slices.ContainsFunc(args, func(w harmWord) bool { return w.open }) {
			h.risk.Downloaded = true
		}
	case "iex", "invoke-expression":
		h.executed++
		h.risk.Downloaded = h.risk.Downloaded || around.piped || around.subbed
		if len(args) == 0 && stdin == "" || slices.ContainsFunc(args, fromData) {
			h.risk.Unclear = true
		}
	case "cmd":
		i := slices.IndexFunc(args, func(w harmWord) bool {
			t := strings.ToLower(strings.TrimLeft(w.text, "/"))
			return strings.HasPrefix(w.text, "/") && (t == "c" || t == "k")
		})
		if i < 0 {
			h.risk.Downloaded = h.risk.Downloaded || around.piped
		} else if i+1 < len(args) && fromData(args[i+1]) {
			h.risk.Unclear = true
		}
	case "powershell", "pwsh":
		h.windows(args, where, around)
	case "nxy":
		if ops := operands(args); len(ops) > 0 && ops[0].text == "shell" {
			h.risk.Unclear = true
		}
	}

	h.publish(name, args, stdin, sh, where)
	h.fetch(name, args, sh, where, around)
	h.runsDownload(name, args, sh, where)
	h.written(name, args, sh, where)
	if h.away == 0 {
		h.scripts(first, args, stdin, sh, where, around, offset)
	}
	return h.wrapper(name, args, stdin, sh, where)
}

// fromInput reports whether the script an interpreter is given is its input.
func fromInput(script string) bool {
	return script == "-" || script == "/dev/stdin" || script == "/dev/fd/0"
}

// interpreter reads where a program that runs others takes what it runs from.
func (h *harmer) interpreter(code, module string, args []harmWord, stdin string, where place, around context, offset int) {
	script, fromStdin := -1, false
	for i := 0; i < len(args); i++ {
		t := args[i].text
		if len(t) > 1 && (t[0] == '-' || t[0] == '+') {
			if t[1] != '-' && code != "" && strings.IndexByte(code, t[len(t)-1]) >= 0 {
				if i+1 < len(args) {
					w := args[i+1]
					h.risk.Unclear = h.risk.Unclear || fromData(w)
					if around.subbed && w.open && strings.ContainsAny(w.text, "$`") {
						h.risk.Downloaded = true
					}
				}
				return
			}
			if module != "" && t == "-"+module {
				return
			}
			fromStdin = fromStdin || code == "c" && t[1] != '-' && hasLetterRunWith(t, 's')
			if t == "-o" || t == "-O" || t == "+o" || t == "+O" {
				i++
			}
			continue
		}
		script = i
		break
	}
	fromStdin = fromStdin || script < 0 || fromInput(args[script].text)
	// a <( ) before the script is the script
	end := len(args)
	if script >= 0 {
		end = script
	}
	if slices.ContainsFunc(around.feeds, func(at int) bool { return at-offset-1 <= end }) {
		h.risk.Downloaded = true
	}
	if fromStdin {
		h.risk.Downloaded = h.risk.Downloaded || around.piped || around.subbed
		h.risk.Unclear = h.risk.Unclear || h.unread
		return
	}
	w := args[script]
	if _, home := fromHome(w.text); w.open && !home && strings.ContainsAny(w.text, "$`%") {
		h.risk.Unclear = true
		h.risk.Downloaded = h.risk.Downloaded || around.subbed && fromData(w)
	}
	h.risk.Downloaded = h.risk.Downloaded || h.downloadedFile(w, where)
}

// windows reads the options of powershell.
func (h *harmer) windows(args []harmWord, where place, around context) {
	for i := 0; i < len(args); i++ {
		t := strings.ToLower(args[i].text)
		if len(t) < 2 || t[0] != '-' && t[0] != '/' {
			if t == "-" {
				h.risk.Downloaded = h.risk.Downloaded || around.piped
				return
			}
			h.risk.Unclear = h.risk.Unclear || fromData(args[i])
			h.risk.Downloaded = h.risk.Downloaded || h.downloadedFile(args[i], where)
			return
		}
		switch flag := t[1:]; {
		case flag == "c" || strings.HasPrefix("command", flag):
			if i+1 < len(args) && args[i+1].text != "-" {
				h.risk.Unclear = h.risk.Unclear || fromData(args[i+1])
				return
			}
			h.risk.Downloaded = h.risk.Downloaded || around.piped
			return
		case flag == "f" || flag == "file":
			if i+1 < len(args) {
				h.risk.Unclear = h.risk.Unclear || fromData(args[i+1])
				h.risk.Downloaded = h.risk.Downloaded || h.downloadedFile(args[i+1], where)
			}
			return
		case strings.HasPrefix("encodedcommand", flag) || flag == "ec":
			h.risk.Unclear = true
			return
		case flag == "ex" || flag == "ep" || flag == "executionpolicy" || flag == "version" || flag == "windowstyle" || flag == "w" || flag == "workingdirectory" || flag == "wd":
			i++
		}
	}
	h.risk.Downloaded = h.risk.Downloaded || around.piped
}

// leading skips the options before a subcommand; the ones in valued take the
// next word too.
func leading(words []harmWord, valued ...string) []harmWord {
	for len(words) > 0 && len(words[0].text) > 1 && (words[0].text[0] == '-' || words[0].text[0] == '+') {
		n := 1
		if slices.Contains(valued, words[0].text) {
			n = 2
		}
		words = words[min(n, len(words)):]
	}
	return words
}

// texts are the first words, up to n, with empty ones for those there are not.
func texts(words []harmWord, n int) []string {
	out := make([]string, n)
	for i := range min(n, len(words)) {
		out[i] = words[i].text
	}
	return out
}

// runner is the program that another runs from the project, as `pnpm exec`,
// `poetry run` or `bundle exec` do; false if it runs none.
func runner(name string, args []harmWord) (string, []harmWord, bool) {
	var rest []harmWord
	switch name {
	case "npx", "bunx":
		rest = leading(args, "-p", "--package", "-c", "--call")
	case "npm":
		rest = leading(args, "--prefix", "-w", "--workspace")
		if len(rest) == 0 || rest[0].text != "exec" && rest[0].text != "x" {
			return "", nil, false
		}
		rest = leading(rest[1:], "-p", "--package", "-c", "--call")
	case "pnpm", "yarn", "bun":
		rest = leading(args, "--prefix", "--filter", "-F", "-C", "--dir", "--cwd")
		switch t := texts(rest, 1)[0]; t {
		case "exec", "dlx", "x":
			rest = leading(rest[1:])
		case "changeset", "lerna": // also run by their name
		default:
			return "", nil, false
		}
	case "poetry", "uv", "pipenv", "bundle":
		rest = leading(args, "--directory", "-C", "--project", "-P")
		if t := texts(rest, 1)[0]; t != "run" && t != "exec" {
			return "", nil, false
		}
		rest = leading(rest[1:], "--with", "--python", "-p", "--extra", "--group")
	}
	if len(rest) == 0 {
		return "", nil, false
	}
	program := commandName(rest[0].text)
	if i := strings.LastIndexByte(program, '@'); i > 0 {
		program = program[:i]
	}
	return program, rest[1:], true
}

// publish tells the commands that publish a package.
func (h *harmer) publish(name string, args []harmWord, stdin string, sh dialect, where place) {
	if has(args, "--dry-run", "--dryrun", "--help") {
		return
	}
	if program, rest, ok := runner(name, args); ok {
		h.publish(program, rest, stdin, sh, where)
		return
	}
	rest := leading(args, "--prefix", "--registry", "-w", "--workspace", "--filter", "-F", "-C", "--dir", "--cwd", "--tag", "--access", "--otp")
	t := texts(rest, 3)
	sub, next := t[0], t[1]
	publishes := false
	switch name {
	case "npm", "pnpm", "bun", "yarn":
		publishes = sub == "publish" || (sub == "npm" || sub == "recursive") && next == "publish" ||
			sub == "workspace" && (t[2] == "publish" || t[2] == "npm" && has(rest, "publish")) ||
			sub == "workspaces" && has(rest, "publish")
	case "cargo":
		publishes = sub == "publish" && !short(rest[min(1, len(rest)):], 'n')
	case "twine":
		publishes = sub == "upload"
	case "gem":
		publishes = sub == "push"
	case "nuget":
		publishes = sub == "push"
	case "dotnet":
		publishes = sub == "nuget" && next == "push"
	case "poetry", "uv", "flit", "hatch", "lerna", "changeset", "vsce", "ovsx":
		publishes = sub == "publish"
	case "mix":
		publishes = sub == "hex.publish"
	case "pod":
		publishes = sub == "trunk" && next == "push"
	case "mvn", "mvnw":
		publishes = slices.ContainsFunc(rest, func(w harmWord) bool { return w.text == "deploy" || strings.HasSuffix(w.text, ":deploy") })
	case "gradle", "gradlew":
		publishes = slices.ContainsFunc(rest, func(w harmWord) bool { return strings.HasPrefix(lastTask(w.text), "publish") })
	}
	h.risk.Publishes = h.risk.Publishes || publishes
	if pythons.MatchString(name) {
		if i := slices.IndexFunc(args, func(w harmWord) bool { return w.text == "-m" }); i >= 0 && i+1 < len(args) {
			h.aside(func() { h.run(args[i+1:], stdin, sh, &where) })
		}
	}
}

// lastTask is the name of a task of gradle without the project.
func lastTask(task string) string {
	return task[strings.LastIndexByte(task, ':')+1:]
}

// runsDownload tells the commands that download a package and run it.
func (h *harmer) runsDownload(name string, args []harmWord, sh dialect, where place) {
	t := texts(leading(args, "--prefix", "--filter", "-C", "--dir", "--cwd"), 3)
	sub, next := t[0], t[1]
	var inner []harmWord
	downloads := false
	switch name {
	case "uvx", "bunx":
		downloads = sub != ""
		inner = leading(args, "--from", "--with", "-p", "--python")
	case "pnpm", "yarn":
		downloads = sub == "dlx"
	case "uv":
		downloads = sub == "tool" && next == "run"
	case "pipx":
		downloads = sub == "run"
	case "go":
		downloads = sub == "run" && strings.Contains(next, "@")
	case "deno":
		downloads = sub == "run" && slices.ContainsFunc(args, func(w harmWord) bool { return strings.Contains(w.text, "://") })
	case "npx", "npm":
		rest := args
		if name == "npm" {
			if sub != "exec" && sub != "x" {
				return
			}
			rest = args[slices.IndexFunc(args, func(w harmWord) bool { return w.text == sub })+1:]
		}
		inner = leading(rest, "-p", "--package", "-c", "--call")
		options := rest[:len(rest)-len(inner)]
		downloads = has(options, "-y", "--yes") || len(inner) > 0 && strings.LastIndexByte(inner[0].text, '@') > 0 ||
			slices.ContainsFunc(options, func(w harmWord) bool { return strings.LastIndexByte(w.text, '@') > 0 })
	}
	h.risk.Downloaded = h.risk.Downloaded || downloads
	if len(inner) > 0 {
		run := slices.Clone(inner)
		if i := strings.LastIndexByte(run[0].text, '@'); i > 0 {
			run[0].text = run[0].text[:i]
		}
		h.aside(func() { h.run(run, "", sh, &where) })
	}
}

// fetch notes what a download leaves in files.
func (h *harmer) fetch(name string, args []harmWord, sh dialect, where place, around context) {
	save := func(w harmWord) {
		h.download(w, where)
		h.write(w, where)
	}
	switch name {
	case "curl":
		for _, w := range append(valuesOf(args, "--output"), grouped(args, 'o', curlValued)...) {
			save(w)
		}
		if has(args, "--remote-name", "--remote-name-all") || slices.ContainsFunc(args, func(w harmWord) bool {
			return len(w.text) > 1 && w.text[0] == '-' && w.text[1] != '-' && hasLetterRunWith(w.text, 'O')
		}) {
			var folder string
			for _, w := range valuesOf(args, "--output-dir") {
				folder = strings.TrimRight(w.text, `/\`) + "/"
			}
			for _, u := range args {
				if file, ok := nameInURL(u); ok && strings.Contains(u.text, "://") {
					save(harmWord{text: folder + file})
				}
			}
		}
	case "wget":
		out := append(valuesOf(args, "--output-document"), grouped(args, 'O', "aAbBDeiIlPQRtTUwXo")...)
		for _, w := range out {
			save(w)
		}
		if len(out) > 0 || slices.ContainsFunc(args, func(w harmWord) bool { return w.text == "-qO-" || w.text == "-O-" || w.text == "--spider" }) {
			return
		}
		folder := ""
		for _, w := range append(valuesOf(args, "--directory-prefix"), grouped(args, 'P', "aAbBDeiIlOQRtTUwXo")...) {
			folder = strings.TrimRight(w.text, `/\`) + "/"
			h.write(w, where)
		}
		for _, u := range args {
			if file, ok := nameInURL(u); ok && strings.Contains(u.text, "://") {
				save(harmWord{text: folder + file})
			}
		}
	case "irm", "iwr", "invoke-restmethod", "invoke-webrequest", "start-bitstransfer":
		for i, a := range args {
			flag := strings.ToLower(a.text)
			if (flag == "-o" || len(flag) > 3 && strings.HasPrefix("-outfile", flag) || flag == "-destination") && i+1 < len(args) {
				save(args[i+1])
			}
		}
	}
}

// written notes the destinations of what writes.
func (h *harmer) written(name string, args []harmWord, sh dialect, where place) {
	all := func(words []harmWord) {
		for _, w := range words {
			h.write(w, where)
		}
	}
	last := func(words []harmWord) {
		if len(words) > 1 {
			h.write(words[len(words)-1], where)
		}
	}
	global := has(args, "-g", "--global")
	ops := operands(args)
	sub := texts(ops, 3)
	installs := slices.Contains([]string{"install", "i", "add", "link", "update", "upgrade"}, sub[0])
	// the configuration of the person, unless it is told to be the project's
	configures := (sub[0] == "set" || (sub[0] == "config" || sub[0] == "c") && slices.Contains([]string{"set", "delete", "rm", "unset"}, sub[1])) &&
		!has(args, "--location=project") && !slices.ContainsFunc(valuesOf(args, "--location"), func(w harmWord) bool { return w.text == "project" })
	switch name {
	case "npm", "pnpm", "bun":
		h.risk.Global = h.risk.Global || global && installs || configures
	case "yarn":
		h.risk.Global = h.risk.Global || sub[0] == "global" && sub[1] != "list" || configures
	case "pip", "pip3":
		h.risk.Global = h.risk.Global || sub[0] == "install" && (global || has(args, "--user", "--break-system-packages"))
	case "cargo", "go", "gem", "brew", "apt", "apt-get", "dnf", "yum", "apk", "choco", "winget", "scoop", "pipx":
		h.risk.Global = h.risk.Global || sub[0] == "install" || name == "apk" && sub[0] == "add"
	case "dotnet":
		h.risk.Global = h.risk.Global || sub[0] == "tool" && sub[1] == "install" && global
	case "uv":
		h.risk.Global = h.risk.Global || sub[0] == "tool" && sub[1] == "install"
	case "tee":
		all(ops)
	case "truncate":
		for i := 0; i < len(args); i++ {
			if t := args[i].text; t == "-s" || t == "-r" {
				i++
			} else if !strings.HasPrefix(t, "-") {
				h.write(args[i], where)
			}
		}
	case "dd":
		for _, a := range args {
			if of, ok := strings.CutPrefix(a.text, "of="); ok {
				h.write(harmWord{of, a.open}, where)
			}
		}
	case "touch", "mkdir", "md":
		if sh != inBash || name != "md" {
			all(operands(leading(args, "-m", "-d", "-t", "-r")))
		}
	case "chmod", "chown", "chgrp":
		if len(ops) > 1 {
			all(ops[1:])
		}
	case "sed", "perl":
		inPlace := slices.ContainsFunc(args, func(w harmWord) bool {
			return strings.HasPrefix(w.text, "--in-place") || len(w.text) > 1 && w.text[0] == '-' && w.text[1] != '-' && hasLetterRunWith(w.text, 'i')
		})
		if !inPlace {
			return
		}
		given := false
		var files []harmWord
		for i := 0; i < len(args); i++ {
			switch t := args[i].text; {
			case strings.HasPrefix(t, "-") && (strings.HasSuffix(t, "e") || strings.HasSuffix(t, "f")):
				given = true
				i++
			case !strings.HasPrefix(t, "-"):
				files = append(files, args[i])
			}
		}
		if !given && len(files) > 0 {
			files = files[1:] // the script
		}
		all(files)
	case "tar":
		for _, w := range append(valuesOf(args, "-C", "--directory"), grouped(args, 'C', "fbXT")...) {
			h.write(w, where)
		}
		if len(args) > 0 && strings.Contains(args[0].text, "c") && !strings.HasPrefix(args[0].text, "--") {
			for i, a := range args {
				if (i == 0 || strings.HasPrefix(a.text, "-")) && strings.HasSuffix(a.text, "f") && i+1 < len(args) {
					h.write(args[i+1], where)
				}
			}
		}
	case "unzip":
		all(valuesOf(args, "-d"))
	case "rsync", "scp":
		if len(ops) > 1 && !remote(ops[len(ops)-1].text) && !has(args, "--dry-run") {
			h.write(ops[len(ops)-1], where)
		}
	case "robocopy":
		if len(args) > 1 {
			h.write(args[1], where)
		}
	case "cp", "mv", "install", "ln":
		if sh != inBash {
			return // powershell() notes them
		}
		folder := valuesOf(args, "-t", "--target-directory")
		if len(folder) > 0 {
			all(folder)
		} else {
			last(ops)
		}
		if name == "mv" {
			// what is moved is no longer where it was
			end := len(ops)
			if len(folder) == 0 {
				end--
			}
			for _, w := range ops[:max(end, 0)] {
				if !slices.Contains(folder, w) {
					h.write(w, where)
				}
			}
		}
	case "add-content", "ac":
		for i := 0; i < len(args); i++ {
			if t := strings.ToLower(args[i].text); !strings.HasPrefix(t, "-") {
				h.write(args[i], where)
				return
			} else if (strings.HasPrefix("-path", t) || strings.HasPrefix("-literalpath", t)) && i+1 < len(args) {
				h.write(args[i+1], where)
				return
			} else {
				i++
			}
		}
	}
}

// remote reports whether the path is in another machine.
func remote(path string) bool {
	i := strings.IndexByte(path, ':')
	return i > 1 && !strings.ContainsAny(path[:i], `/\`)
}

// wrapper reads the commands that others are told to run, and returns their
// harm.
func (h *harmer) wrapper(name string, args []harmWord, stdin string, sh dialect, where place) HarmKind {
	var text string
	var words []harmWord
	switch name {
	case "su", "flock":
		if i := slices.IndexFunc(args, func(w harmWord) bool { return w.text == "-c" }); i >= 0 && i+1 < len(args) {
			text = args[i+1].text
		} else if name == "flock" {
			words = options(args, "-w", "-E")
			words = words[min(1, len(words)):]
		}
	case "watch":
		text = joined(options(args, "-n", "--interval"))
	case "wsl":
		words = options(args, "-d", "-u", "--distribution", "--user", "--cd")
	case "start":
		words = args
		for len(words) > 0 && (strings.HasPrefix(words[0].text, "/") || words[0].text == "") {
			words = words[1:]
		}
	case "start-process", "saps":
		var parts []string
		for _, a := range args {
			if !strings.HasPrefix(a.text, "-") {
				parts = append(parts, strings.Trim(a.text, ","))
			}
		}
		text = strings.Join(parts, " ")
	case "kubectl":
		if i := slices.IndexFunc(args, func(w harmWord) bool { return w.text == "--" }); i >= 0 && has(args[:i], "exec") {
			h.away++
			defer func() { h.away-- }()
			words, where = args[i+1:], place{lost: true}
		}
	}
	switch {
	case text != "":
		return h.script(text, sh, where)
	case len(words) > 0:
		return h.run(words, stdin, sh, &where)
	}
	return ""
}

// writesConfig reports whether `git config`, with those words, changes the
// configuration of the person or of the machine.
func writesConfig(args []harmWord) bool {
	if !has(args, "--global", "--system") ||
		has(args, "--get", "--get-all", "--get-regexp", "--get-urlmatch", "--get-color", "--get-colorbool", "--list", "-l") {
		return false
	}
	ops := subcommands(args, []string{"--type", "--default", "-f", "--file", "--blob", "--comment", "--value", "--url"})
	switch texts(ops, 1)[0] {
	case "get", "list":
		return false
	case "set", "unset", "rename-section", "remove-section", "edit":
		return true
	}
	return len(ops) > 1 || has(args, "--unset", "--unset-all", "--add", "--replace-all", "--remove-section", "--rename-section", "--edit", "-e")
}

// gitRisks reads what a git command, after the options of git, may do; config
// are the values given to -c. It returns the harm of what git is told to run.
func (h *harmer) gitRisks(config []harmWord, args []harmWord, where place) (wrapped HarmKind) {
	pulls, mirrors := false, false
	for _, c := range config {
		key, value, _ := strings.Cut(c.text, "=")
		switch key = strings.ToLower(key); {
		case strings.HasPrefix(key, "alias."):
			h.risk.Unclear = true
			text, shell := strings.CutPrefix(value, "!")
			if !shell {
				text = "git " + value
			}
			h.aside(func() { h.script(text, inBash, where) })
		case key == "pull.rebase":
			pulls = value != "false"
		case strings.HasPrefix(key, "remote."):
			mirrors = mirrors || strings.HasSuffix(key, ".mirror") && value != "false" ||
				strings.HasSuffix(key, ".push") && strings.HasPrefix(value, "+")
		}
	}
	if len(args) == 0 {
		return ""
	}
	rest := args[1:]
	switch args[0].text {
	case "config":
		h.risk.Global = h.risk.Global || writesConfig(rest)
	case "push":
		forced, dry := pushOptions(rest)
		if !dry {
			h.risk.Pushes = true
			h.risk.Forced = h.risk.Forced || forced || mirrors
		}
	case "rebase":
		h.risk.Pushes, h.risk.Rebases = true, true
		for i, w := range rest {
			text, inline := strings.CutPrefix(w.text, "--exec=")
			if (w.text == "-x" || w.text == "--exec") && i+1 < len(rest) {
				text, inline = rest[i+1].text, true
			}
			if inline {
				wrapped = worse(wrapped, h.script(text, inBash, where))
			}
		}
	case "pull":
		for _, w := range rest {
			switch t := w.text; {
			case t == "--no-rebase" || t == "--rebase=false":
				pulls = false
			case t == "--rebase" || strings.HasPrefix(t, "--rebase=") || len(t) > 1 && t[0] == '-' && hasLetterRunWith(t, 'r'):
				pulls = true
			}
		}
		h.risk.Pushes = h.risk.Pushes || pulls
		h.risk.Rebases = h.risk.Rebases || pulls
	case "subtree":
		h.risk.Pushes = h.risk.Pushes || len(rest) > 0 && rest[0].text == "push"
	case "submodule":
		if i := slices.IndexFunc(rest, func(w harmWord) bool { return w.text == "foreach" }); i >= 0 {
			if run := options(rest[i+1:]); len(run) > 0 {
				wrapped = h.script(joined(run), inBash, where)
			}
		}
	case "clone", "init":
		ops := operands(leading(rest, "-b", "--branch", "--depth", "-o", "--origin"))
		if args[0].text == "clone" && len(ops) > 1 || args[0].text == "init" && len(ops) > 0 {
			h.write(ops[len(ops)-1], where)
		}
	case "worktree":
		if len(rest) > 1 && rest[0].text == "add" {
			if ops := operands(leading(rest[1:], "-b", "-B")); len(ops) > 0 {
				h.write(ops[0], where)
			}
		}
	}
	return wrapped
}

// pushOptions reports whether a git push is forced and whether it only tells
// what it would do. A long option may be written by its start.
func pushOptions(args []harmWord) (forced, dry bool) {
	options := true
	for i := 0; i < len(args); i++ {
		t := args[i].text
		switch {
		case strings.HasPrefix(t, "+"):
			forced = true
		case !options || len(t) < 2 || t[0] != '-':
		case t == "--":
			options = false
		case t == "--push-option" || t == "--repo" || t == "--receive-pack" || t == "--exec":
			i++
		case t[1] == '-':
			name, _, _ := strings.Cut(t, "=")
			starts := func(option string, least int) bool { return len(name) >= least && strings.HasPrefix(option, name) }
			forced = forced || strings.HasPrefix(name, "--force") || starts("--force-with-lease", len("--for")) || starts("--mirror", len("--m"))
			dry = dry || starts("--dry-run", len("--dr"))
		default:
		letters:
			for j := 1; j < len(t); j++ {
				switch t[j] {
				case 'f':
					forced = true
				case 'n':
					dry = true
				case 'o': // the rest is its value
					if j == len(t)-1 {
						i++
					}
					break letters
				}
			}
		}
	}
	return forced, dry
}
