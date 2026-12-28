package filter

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Script is a file whose content says what a command runs.
type Script struct {
	Path string // absolute
	// Name is the script of a package.json, run with its pre and post ones, or
	// the target of a Makefile or of a justfile; "" for a file that is run as it
	// is, or for the default target.
	Name string
}

// interpreterOptions are the options of a program that runs the file it is given.
type interpreterOptions struct {
	inline string   // the letters that take the program in the command
	long   []string // the same, as long options
	valued []string // take the next word
	loads  []string // take a file that is run too
}

var (
	shellOptions = interpreterOptions{inline: "c", valued: []string{"--rcfile", "--init-file"}}
	nodeOptions  = interpreterOptions{
		inline: "ep", long: []string{"--eval", "--print"},
		valued: []string{"-C", "--conditions", "--env-file", "--title", "--input-type", "--test-reporter", "--test-reporter-destination"},
		loads:  []string{"-r", "--require", "--import", "--loader", "--experimental-loader"},
	}
	interpreters = map[string]interpreterOptions{
		"python": {inline: "c", valued: []string{"-W", "-X"}},
		"node":   nodeOptions,
		"tsx":    nodeOptions,
		"ruby":   {inline: "e", valued: []string{"-I", "-C", "-E"}, loads: []string{"-r"}},
		"perl":   {inline: "eE", valued: []string{"-I"}},
		"php":    {inline: "r", valued: []string{"-c", "-d"}},
	}
	denoOptions = interpreterOptions{valued: []string{"-c", "--config", "--import-map", "--location", "--seed"}}
)

var (
	scriptExtensions  = []string{".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".py", ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".tsx", ".jsx", ".rb", ".pl", ".php"}
	windowsExtensions = []string{".ps1", ".bat", ".cmd"}
	// systemFolders hold programs that are installed, not scripts of the work.
	systemFolders = []string{"/bin/", "/sbin/", "/usr/", "/opt/"}
)

// The commands of each package manager that are not a script of package.json.
var managerCommands = []string{
	"install", "i", "add", "remove", "rm", "uninstall", "update", "up", "upgrade", "link", "unlink", "init", "create",
	"publish", "pack", "audit", "outdated", "list", "ls", "why", "info", "view", "config", "set", "get", "login", "logout",
	"whoami", "cache", "store", "prune", "dedupe", "import", "rebuild", "patch", "version", "help", "exec", "dlx", "x",
	"plugin", "node", "npm", "bin", "licenses", "global", "env", "setup", "root", "deploy", "fetch", "approve-builds",
}

var bunCommands = []string{"build", "repl", "pm"}

// scripts notes the files that one command, already unwrapped, runs.
func (h *harmer) scripts(first harmWord, args []harmWord, stdin string, sh dialect, where place, around context, offset int) {
	name := commandName(first.text)
	if pythons.MatchString(name) {
		name = "python"
	}
	options, interprets := interpreters[name]
	if name == "tsx" && len(args) > 0 && args[0].text == "watch" {
		args, offset = args[1:], offset+1
	}
	switch {
	case slices.Contains(shells, name):
		h.interpreted(shellOptions, true, args, stdin, where, around, offset)
	case interprets:
		h.interpreted(options, false, args, stdin, where, around, offset)
	case name == "source" || name == ".":
		if len(around.procs) > 0 {
			h.risk.Unseen = true
		} else if len(args) > 0 {
			h.runs(args[0], "", where)
		}
	case name == "deno":
		h.deno(args, stdin, where, around, offset)
	case name == "powershell" || name == "pwsh":
		h.powershellFile(args, where, around)
	case name == "call" && sh == inCmd:
		if len(args) > 0 {
			h.scripts(args[0], args[1:], stdin, sh, where, around, offset+1)
		}
	case name == "go":
		h.goRun(args, where)
	case name == "npm" || name == "pnpm" || name == "yarn" || name == "bun":
		h.packageManager(name, args, where)
	case name == "make" || name == "gmake" || name == "mingw32-make":
		h.make(args, where)
	case name == "just":
		h.just(args, where)
	default:
		h.program(first, sh, where)
	}
	if program, rest, ok := runner(name, args); ok {
		word := args[len(args)-len(rest)-1]
		if i := strings.LastIndexByte(word.text, '@'); i > 0 {
			word.text = word.text[:i]
		}
		if slices.Contains(scriptExtensions, strings.ToLower(filepath.Ext(program))) {
			h.runs(word, "", where)
		} else {
			h.scripts(word, rest, stdin, sh, where, context{}, 0)
		}
	}
}

// program notes a command that is itself a script: one written as a path or, out
// of bash, the name of a script of the folder.
func (h *harmer) program(first harmWord, sh dialect, where place) {
	text := first.text
	ext := strings.ToLower(filepath.Ext(text))
	switch {
	case ext == ".exe" || strings.Contains(text, "://"):
	case strings.ContainsAny(text, `/\`):
		installed := slices.ContainsFunc(systemFolders, func(f string) bool { return strings.HasPrefix(text, f) })
		if !installed || slices.Contains(scriptExtensions, ext) {
			h.runs(first, "", where)
		}
	case sh != inBash && slices.Contains(windowsExtensions, ext):
		h.runs(first, "", where)
	case sh == inCmd && ext == "" && !first.open && !where.lost:
		// cmd looks in the folder before the PATH
		for _, dir := range where.dirs {
			for _, e := range []string{".bat", ".cmd"} {
				if found, folder := h.exists(filepath.Join(dir, text+e)); found && !folder {
					h.ran(filepath.Join(dir, text+e), "")
				}
			}
		}
	}
}

func (h *harmer) ran(path, name string) {
	if s := (Script{path, name}); !slices.Contains(h.risk.Scripts, s) {
		h.risk.Scripts = append(h.risk.Scripts, s)
	}
}

// runs notes the file a word names, with the script or target that is run of it.
func (h *harmer) runs(w harmWord, name string, where place) {
	if rest, ok := fromHome(w.text); ok && !strings.ContainsAny(rest, "$`%*?") {
		if home, err := os.UserHomeDir(); err == nil {
			h.ran(filepath.Join(home, rest), name)
			return
		}
	}
	paths, ok := h.paths(w, where)
	if !ok || strings.Contains(w.text, "://") {
		h.risk.Unseen = true
		return
	}
	for _, p := range paths {
		h.ran(p, name)
	}
}

// interpreted reads which file a program that runs others is given.
func (h *harmer) interpreted(o interpreterOptions, shell bool, args []harmWord, stdin string, where place, around context, offset int) {
	script, fromStdin := -1, false
	for i := 0; i < len(args); i++ {
		t := args[i].text
		if len(t) < 2 || t[0] != '-' && t[0] != '+' {
			script = i
			break
		}
		flag, value, inline := strings.Cut(t, "=")
		short := t[1] != '-'
		switch {
		case t == "--":
			if i+1 < len(args) {
				script = i + 1
			}
			i = len(args)
		case slices.Contains(o.loads, flag):
			w := harmWord{value, args[i].open}
			if !inline && i+1 < len(args) {
				i++
				w = args[i]
			}
			// a name without a path is of an installed module
			if strings.HasPrefix(w.text, ".") || strings.HasPrefix(w.text, "/") || w.open {
				h.runs(w, "", where)
			}
		case t == "--run" && i+1 < len(args):
			h.packageScript(args[i+1], where)
			return
		case slices.Contains(o.long, flag):
			return
		case slices.Contains(o.valued, t):
			i++
		case shell && short && hasLetterRunWith(t, 'c'):
			return
		case shell && short && (t[len(t)-1] == 'o' || t[len(t)-1] == 'O'):
			i++
		case shell && short && hasLetterRunWith(t, 's'):
			fromStdin = true
		case !shell && short && (strings.IndexByte(o.inline, t[1]) >= 0 || strings.IndexByte(o.inline, t[len(t)-1]) >= 0):
			return
		case !shell && short && t[1] == 'm' && o.inline == "c": // a module of python
			module := t[2:]
			if module == "" && i+1 < len(args) {
				module = args[i+1].text
			}
			h.module(module, where)
			return
		}
		if fromStdin && script >= 0 {
			break
		}
	}
	end := len(args)
	if script >= 0 {
		end = script
	}
	// a <( ) before the script is the script
	if slices.ContainsFunc(around.procs, func(at int) bool { return at-offset-1 <= end }) {
		h.risk.Unseen = true
		return
	}
	if !fromStdin && script >= 0 && !fromInput(args[script].text) {
		h.runs(args[script], "", where)
		return
	}
	h.fromRedirect(stdin, where, around)
}

// module notes the file of a module of python that is in the folder; one that is
// not there is installed.
func (h *harmer) module(name string, where place) {
	if name == "" || where.lost {
		return
	}
	path := filepath.FromSlash(strings.ReplaceAll(name, ".", "/"))
	for _, dir := range where.dirs {
		for _, file := range []string{path + ".py", filepath.Join(path, "__main__.py")} {
			full := filepath.Join(dir, file)
			if found, folder := h.exists(full); found && !folder {
				h.ran(full, "")
			}
		}
	}
}

// fromRedirect notes what an interpreter reads from its input, when that is not
// written in the command.
func (h *harmer) fromRedirect(stdin string, where place, around context) {
	switch {
	case around.input != nil:
		h.runs(*around.input, "", where)
	case stdin == "" && h.unread:
		h.risk.Unseen = true
	}
}

func (h *harmer) deno(args []harmWord, stdin string, where place, around context, offset int) {
	rest := leading(args)
	if len(rest) == 0 {
		h.fromRedirect(stdin, where, around)
		return
	}
	switch sub := rest[0].text; {
	case sub == "run" || sub == "serve" || sub == "watch":
		h.interpreted(denoOptions, false, rest[1:], stdin, where, around, offset)
	case sub == "task":
		h.risk.Unseen = true // of deno.json or of package.json
	case slices.Contains(scriptExtensions, strings.ToLower(filepath.Ext(sub))):
		h.runs(rest[0], "", where)
	}
}

// powershellFile is the -File of powershell; a command written in it is read as
// any other.
func (h *harmer) powershellFile(args []harmWord, where place, around context) {
	for i := 0; i < len(args); i++ {
		t := strings.ToLower(args[i].text)
		if len(t) < 2 || t[0] != '-' && t[0] != '/' {
			return
		}
		switch flag := t[1:]; {
		case flag == "c" || strings.HasPrefix("command", flag) || flag == "ec" || strings.HasPrefix("encodedcommand", flag):
			return
		case flag == "f" || flag == "file":
			if i+1 < len(args) && args[i+1].text != "-" {
				h.runs(args[i+1], "", where)
				return
			}
			i = len(args)
		case flag == "ex" || flag == "ep" || flag == "executionpolicy" || flag == "version" || flag == "windowstyle" || flag == "w" || flag == "workingdirectory" || flag == "wd":
			i++
		}
	}
	if around.input != nil {
		h.runs(*around.input, "", where)
	}
}

// goRun notes the files of `go run`; a package is not a script.
func (h *harmer) goRun(args []harmWord, where place) {
	if len(args) > 1 && args[0].text == "-C" {
		h.move(args[1:2], &where)
		args = args[2:]
	}
	if len(args) == 0 || args[0].text != "run" {
		return
	}
	rest := leading(args[1:], "-exec", "-tags", "-ldflags", "-gcflags", "-asmflags", "-mod", "-modfile", "-overlay", "-p", "-C")
	for _, w := range rest {
		if !strings.HasSuffix(w.text, ".go") {
			return
		}
		h.runs(w, "", where)
	}
}

// packageManager notes the script of package.json that npm and the like run.
func (h *harmer) packageManager(manager string, args []harmWord, where place) {
	dir := where
	elsewhere := false // in other packages, which cannot be told
	var ops []harmWord
	for i := 0; i < len(args); i++ {
		t := args[i].text
		flag, value, inline := strings.Cut(t, "=")
		// after the name of the script, only npm takes options for itself
		if t == "--" || manager != "npm" && (len(ops) > 1 || len(ops) == 1 && ops[0].text != "run") && strings.HasPrefix(t, "-") {
			break
		}
		switch flag {
		case "--prefix", "--dir", "--cwd", "-C":
			w := harmWord{value, args[i].open}
			if !inline && i+1 < len(args) {
				i++
				w = args[i]
			}
			h.move([]harmWord{w}, &dir)
		case "-w", "--workspace", "--filter", "-F":
			elsewhere = true
			if !inline {
				i++
			}
		case "--workspaces", "-ws", "-r", "--recursive":
			elsewhere = true
		default:
			if !strings.HasPrefix(t, "-") {
				ops = append(ops, args[i])
			}
		}
	}
	if h.installs(manager, args, ops, dir, elsewhere) {
		return
	}
	if len(ops) == 0 {
		return
	}
	var script harmWord
	switch sub := ops[0].text; {
	case sub == "run" || manager == "npm" && (sub == "run-script" || sub == "rum" || sub == "urn"):
		if len(ops) < 2 {
			return // it only lists them
		}
		script = ops[1]
	case sub == "test" || sub == "start" || sub == "stop" || sub == "restart":
		script = ops[0]
	case manager == "npm":
		if sub != "t" && sub != "tst" {
			return
		}
		script = harmWord{text: "test"}
	case (sub == "workspace" || sub == "workspaces") && manager != "bun":
		h.risk.Unseen = h.risk.Unseen || !has(ops, "list", "info")
		return
	case slices.Contains(managerCommands, sub) || manager == "bun" && slices.Contains(bunCommands, sub):
		return
	default:
		script = ops[0]
	}
	// bun runs files too
	if manager == "bun" && (strings.ContainsAny(script.text, `/\`) || slices.Contains(scriptExtensions, strings.ToLower(filepath.Ext(script.text)))) {
		h.runs(script, "", dir)
		return
	}
	if elsewhere {
		h.risk.Unseen = true
		return
	}
	h.packageScript(script, dir)
}

// The names of the install of each package manager, and those that also test.
var (
	installNames = []string{"install", "i", "ci", "add", "in", "ins", "inst", "insta", "instal", "isnt", "isnta", "isntal", "isntall", "clean-install", "ic", "install-clean", "rebuild"}
	installTests = []string{"it", "cit", "install-test", "install-ci-test"}
)

// installs notes the package.json whose install scripts are run, and reports
// whether the command is an install. A package given to it does not take them
// out: its name cannot be told from the value of an option.
func (h *harmer) installs(manager string, args, ops []harmWord, where place, elsewhere bool) bool {
	if has(args, "--ignore-scripts", "--dry-run", "--help", "-h", "--version", "-v", "-g", "--global") {
		return false
	}
	sub := ""
	if len(ops) > 0 {
		sub = ops[0].text
	}
	tests := manager == "npm" && slices.Contains(installTests, sub)
	switch {
	case sub == "" && manager == "yarn":
	case tests:
	// add is an install only for npm
	case sub == "add" && manager != "npm" || !slices.Contains(installNames, sub):
		return false
	}
	if elsewhere || where.lost {
		h.risk.Unseen = true
		return true
	}
	for _, dir := range where.dirs {
		for {
			path := filepath.Join(dir, "package.json")
			if found, folder := h.exists(path); found && !folder {
				if !slices.Contains(h.risk.Installs, path) {
					h.risk.Installs = append(h.risk.Installs, path)
				}
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	if tests {
		h.packageScript(harmWord{text: "test"}, where)
	}
	return true
}

// packageScript notes the package.json of the folder, or of the closest one
// above it.
func (h *harmer) packageScript(script harmWord, where place) {
	if script.open || where.lost {
		h.risk.Unseen = true
		return
	}
	for _, dir := range where.dirs {
		h.closest(dir, true, script.text, "package.json")
	}
}

// closest notes the first of those files there is in dir or, if above, in the
// folders that hold it.
func (h *harmer) closest(dir string, above bool, name string, files ...string) {
	for {
		for _, file := range files {
			path := filepath.Join(dir, file)
			if found, folder := h.exists(path); found && !folder {
				h.ran(path, name)
				return
			}
		}
		parent := filepath.Dir(dir)
		if !above || parent == dir {
			h.risk.Unseen = true
			return
		}
		dir = parent
	}
}

func (h *harmer) make(args []harmWord, where place) {
	var files, targets []harmWord
	for i := 0; i < len(args); i++ {
		t := args[i].text
		flag, value, inline := strings.Cut(t, "=")
		switch {
		case slices.Contains([]string{"-n", "--just-print", "--dry-run", "--recon", "-q", "--question", "-v", "--version", "-h", "--help"}, t):
			return
		case flag == "-C" || flag == "--directory":
			w := harmWord{value, args[i].open}
			if !inline && i+1 < len(args) {
				i++
				w = args[i]
			}
			h.move([]harmWord{w}, &where)
		case strings.HasPrefix(t, "-C"):
			h.move([]harmWord{{t[2:], args[i].open}}, &where)
		case flag == "-f" || flag == "--file" || flag == "--makefile":
			if inline {
				files = append(files, harmWord{value, args[i].open})
			} else if i+1 < len(args) {
				i++
				files = append(files, args[i])
			}
		case t == "-I" || t == "-o" || t == "-W":
			i++
		case t == "-j" || t == "-l":
			if i+1 < len(args) && allDigits.MatchString(args[i+1].text) {
				i++
			}
		case strings.HasPrefix(t, "-"):
		case inline:
			h.risk.Assigned = append(h.risk.Assigned, t)
		default:
			targets = append(targets, args[i])
		}
	}
	if len(targets) == 0 {
		targets = []harmWord{{}}
	}
	for _, target := range targets {
		switch {
		case target.open || where.lost:
			h.risk.Unseen = true
		case len(files) > 0:
			for _, f := range files {
				h.runs(f, target.text, where)
			}
		default:
			for _, dir := range where.dirs {
				h.closest(dir, false, target.text, "GNUmakefile", "makefile", "Makefile")
			}
		}
	}
}

func (h *harmer) just(args []harmWord, where place) {
	var file *harmWord
	var recipe harmWord
	i := 0
	for ; i < len(args) && recipe.text == ""; i++ {
		t := args[i].text
		flag, value, inline := strings.Cut(t, "=")
		switch {
		case slices.Contains([]string{"-l", "--list", "--summary", "--dump", "-s", "--show", "-n", "--dry-run", "--evaluate", "-V", "--version", "-h", "--help"}, flag):
			return
		case flag == "-f" || flag == "--justfile":
			w := harmWord{value, args[i].open}
			if !inline && i+1 < len(args) {
				i++
				w = args[i]
			}
			file = &w
		case flag == "-d" || flag == "--working-directory" || flag == "--shell" || flag == "--shell-arg" || flag == "--color" || flag == "--dotenv-path" || flag == "-E":
			if !inline {
				i++
			}
		case t == "--set":
			i += 2
		case strings.HasPrefix(t, "-"):
		case inline:
			h.risk.Assigned = append(h.risk.Assigned, t)
		default:
			recipe = args[i] // what follows may be its parameters
		}
	}
	for _, w := range args[min(i, len(args)):] {
		h.risk.Params = append(h.risk.Params, w.text)
	}
	switch {
	case recipe.open || where.lost:
		h.risk.Unseen = true
	case file != nil:
		h.runs(*file, recipe.text, where)
	default:
		for _, dir := range where.dirs {
			h.closest(dir, true, recipe.text, "justfile", "Justfile", ".justfile")
		}
	}
}
