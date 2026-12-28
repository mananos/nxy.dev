package pi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/filter"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	packageCap = 1 << 20 // of a package.json, of which only some scripts are sent
	sniffed    = 8 << 10 // what tells a binary apart
	scriptsMax = 16      // how many files may be followed
)

// seenScript is a script as the reviewer gets it.
type seenScript struct {
	Path    string `json:"path"`
	Run     string `json:"run,omitempty"` // the script or target that is run of it
	Content string `json:"content,omitempty"`
	Binary  bool   `json:"binary,omitempty"` // its content is not sent

	file    string // the path as it is on disk
	sum     [sha256.Size]byte
	recipes []string // what it runs, of a Makefile or a justfile
}

var (
	shellExtensions   = []string{".sh", ".bash", ".zsh"}
	windowsExtensions = []string{".ps1", ".bat", ".cmd"}
	// installScripts are the ones of package.json that an install runs.
	installScripts = []string{"preinstall", "install", "postinstall", "prepublish", "preprepare", "prepare", "postprepare"}
	// compiledHeaders start an ELF, a PE and a Mach-O program.
	compiledHeaders = []string{"\x7fELF", "MZ", "\xfe\xed\xfa\xce", "\xfe\xed\xfa\xcf", "\xce\xfa\xed\xfe", "\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe"}
	// sourceExtensions are of a script, whatever it starts with.
	sourceExtensions = []string{".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".py", ".js", ".mjs", ".cjs", ".ts", ".rb", ".pl", ".php"}
	justfiles        = []string{"justfile", ".justfile"}
	makefiles        = []string{"makefile", "gnumakefile", "justfile", ".justfile"}
	shebang          = regexp.MustCompile(`^#!.*sh\b`)
	// what brings more of a Makefile or a justfile from another file
	included = regexp.MustCompile(`(?m)^[ \t]*(-include|sinclude|include|import\??|mod\??)[ \t]`)
)

// readScripts reads every script that a command with that risk runs in dir, and
// those they run. It fails if some cannot be seen whole or is about to change.
func readScripts(dir string, risk filter.Risk) ([]seenScript, error) {
	r := &scriptReader{dir: dir}
	if err := r.follow(risk); err != nil {
		return nil, err
	}
	files := slices.Clone(r.installed)
	for _, s := range r.seen {
		files = append(files, s.file)
	}
	for _, file := range files {
		if slices.ContainsFunc(append(r.writes, risk.Writes...), func(w string) bool { return pathKey(w) == pathKey(file) || within(w, file) }) {
			return nil, words.NewFault("pi.review.script_changed")
		}
	}
	return r.seen, nil
}

type scriptReader struct {
	dir       string
	seen      []seenScript
	done      []filter.Script
	installed []string // the package.json read for their install
	size      int
	writes    []string // what the scripts write to
}

// first keeps the first failure: the rest is still read, since what a script
// does counts also when another cannot be seen.
func first(kept *error, err error) {
	if *kept == nil {
		*kept = err
	}
}

// follow reads the scripts of one command.
func (r *scriptReader) follow(command filter.Risk) (failed error) {
	hidden := words.NewFault("pi.review.unseen_script")
	if command.Unseen {
		first(&failed, hidden)
	}
	var missing, there []filter.Script
	for _, s := range command.Scripts {
		// looking at a path of the network would connect to its host
		if strings.HasPrefix(s.Path, `\\`) || strings.HasPrefix(s.Path, "//") || HoldsKeys(s.Path) {
			first(&failed, hidden)
		} else if found, folder := onDisk(s.Path); !found || folder {
			missing = append(missing, s)
		} else {
			there = append(there, s)
		}
	}
	for _, s := range there {
		if slices.Contains(r.done, s) {
			continue
		}
		if len(r.done) == scriptsMax {
			first(&failed, words.NewFault("pi.review.too_long"))
			break
		}
		r.done = append(r.done, s)
		first(&failed, r.read(s, command))
	}
	for _, path := range command.Installs {
		first(&failed, r.install(path))
	}
	// a command may be read as running it in more than one folder
	for _, m := range missing {
		if !slices.ContainsFunc(there, func(s filter.Script) bool {
			return s.Name == m.Name && filepath.Base(s.Path) == filepath.Base(m.Path)
		}) {
			first(&failed, hidden)
		}
	}
	return failed
}

// load reads up to one byte more than limit of a file, with its fingerprint.
func load(path string, limit int) (content []byte, print [sha256.Size]byte, err error) {
	hidden := words.NewFault("pi.review.unseen_script")
	f, err := openScript(path)
	if err != nil {
		return nil, print, hidden
	}
	defer f.Close()
	sum := sha256.New()
	content, err = io.ReadAll(io.LimitReader(io.TeeReader(f, sum), int64(limit)+1))
	if err != nil {
		return nil, print, hidden
	}
	// the rest only counts for the fingerprint
	if _, err := io.Copy(sum, f); err != nil {
		return nil, print, hidden
	}
	sum.Sum(print[:0])
	return content, print, nil
}

// compiled reports whether it is a program and no script that is hard to read.
func compiled(base string, content []byte) bool {
	return !slices.Contains(sourceExtensions, filepath.Ext(base)) &&
		bytes.IndexByte(content[:min(len(content), sniffed)], 0) >= 0 &&
		slices.ContainsFunc(compiledHeaders, func(h string) bool { return bytes.HasPrefix(content, []byte(h)) })
}

// read reads one script and follows what it runs. by is the command that runs it.
func (r *scriptReader) read(s filter.Script, by filter.Risk) (failed error) {
	hidden := words.NewFault("pi.review.unseen_script")
	long := words.NewFault("pi.review.too_long")
	base := strings.ToLower(filepath.Base(s.Path))
	ext := filepath.Ext(base)
	limit := scriptsCap
	if base == "package.json" {
		limit = packageCap
	}
	content, print, err := load(s.Path, limit)
	if err != nil {
		return err
	}
	seen := seenScript{Path: s.Path, Run: s.Name, file: s.Path, sum: print}

	if compiled(base, content) {
		seen.Binary = true
		r.seen = append(r.seen, seen)
		return nil
	}
	if len(content) > limit {
		return long
	}
	if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		// it is not sent, but what can be read of it still counts
		first(&failed, hidden)
		content = bytes.ReplaceAll(content, []byte{0}, nil)
	}
	seen.Content = string(content)

	var commands []string
	dir := r.dir
	recipe, windows := false, false
	switch {
	case base == "package.json":
		if seen.Content, commands, err = packageScripts(content, s.Name); err != nil {
			return err
		}
		dir = filepath.Dir(s.Path)
	case slices.Contains(makefiles, base) || ext == ".mk" || ext == ".just":
		if included.Match(content) {
			first(&failed, hidden)
		}
		dir, recipe = filepath.Dir(s.Path), true
		var sure bool
		if slices.Contains(justfiles, base) || ext == ".just" {
			commands, sure = justRecipes(seen.Content, s.Name, by.Assigned, by.Params)
		} else {
			commands, sure = makeRecipes(seen.Content, s.Name, by.Assigned)
		}
		if !sure {
			first(&failed, hidden)
		}
		seen.recipes = commands
	case slices.Contains(windowsExtensions, ext):
		// PowerShell and cmd have too many ways to say what they do
		first(&failed, words.NewFault("pi.review.windows_script"))
		commands, windows = []string{seen.Content}, true
	case slices.Contains(shellExtensions, ext) || shebang.Match(content):
		commands = []string{seen.Content}
	}
	// a Makefile read for another target goes only once
	if i := slices.IndexFunc(r.seen, func(o seenScript) bool { return o.file == s.Path && o.Content == seen.Content }); i >= 0 {
		r.seen[i].recipes = append(r.seen[i].recipes, seen.recipes...)
	} else {
		if r.size += len(seen.Content); r.size > scriptsCap {
			first(&failed, long)
		}
		r.seen = append(r.seen, seen)
	}
	for _, command := range commands {
		var found filter.Risk
		if windows {
			found = filter.RisksOfFile(s.Path, command, dir, onDisk)
		} else {
			found = filter.Risks(command, dir, onDisk)
		}
		if recipe {
			if found.Unclear {
				first(&failed, hidden)
			}
			// what is not a file that exists is left to the reviewer, who gets the
			// whole Makefile
			found.Scripts = slices.DeleteFunc(found.Scripts, func(s filter.Script) bool {
				exists, folder := onDisk(s.Path)
				return !exists || folder
			})
		}
		r.writes = append(r.writes, found.Writes...)
		first(&failed, r.follow(found))
	}
	return failed
}

// install reads the scripts of a package.json that an install runs.
func (r *scriptReader) install(path string) (failed error) {
	if slices.Contains(r.installed, path) {
		return nil
	}
	r.installed = append(r.installed, path)
	hidden := words.NewFault("pi.review.unseen_script")
	content, print, err := load(path, packageCap)
	if err != nil {
		return err
	}
	var file struct {
		Scripts map[string]string `json:"scripts"`
	}
	if len(content) > packageCap || json.Unmarshal(content, &file) != nil {
		return hidden
	}
	run := map[string]string{}
	var commands []string
	for _, key := range installScripts {
		if command, ok := file.Scripts[key]; ok {
			run[key] = command
			commands = append(commands, command)
		}
	}
	if len(run) == 0 {
		return nil
	}
	sent, err := plainJSON(run)
	if err != nil {
		return hidden
	}
	if r.size += len(sent); r.size > scriptsCap {
		first(&failed, words.NewFault("pi.review.too_long"))
	}
	r.seen = append(r.seen, seenScript{Path: path, Run: "install", Content: sent, file: path, sum: print})
	for _, command := range commands {
		found := filter.Risks(command, filepath.Dir(path), onDisk)
		r.writes = append(r.writes, found.Writes...)
		first(&failed, r.follow(found))
	}
	return failed
}

// openScript opens a regular file: opening a pipe would wait for who writes it.
func openScript(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || runtime.GOOS == "windows" && strings.Contains(path[len(filepath.VolumeName(path)):], ":") {
		return nil, os.ErrInvalid
	}
	return os.Open(path)
}

// packageScripts are the script of that name of a package.json, with its pre and
// post ones, as they are sent and as the commands they run.
func packageScripts(content []byte, name string) (string, []string, error) {
	var file struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(content, &file) != nil || file.Scripts[name] == "" {
		return "", nil, words.NewFault("pi.review.unseen_script")
	}
	run := map[string]string{}
	var commands []string
	for _, key := range []string{"pre" + name, name, "post" + name} {
		if command, ok := file.Scripts[key]; ok {
			run[key] = command
			commands = append(commands, command)
		}
	}
	sent, err := plainJSON(run)
	if err != nil {
		return "", nil, words.NewFault("pi.review.unseen_script")
	}
	return sent, commands, nil
}

// stillSame fails if a script is no longer the one that was reviewed.
func stillSame(scripts []seenScript) error {
	changed := words.NewFault("pi.review.script_changed")
	for _, s := range scripts {
		f, err := openScript(s.file)
		if err != nil {
			return changed
		}
		sum := sha256.New()
		_, err = io.Copy(sum, f)
		f.Close()
		if err != nil || !bytes.Equal(sum.Sum(nil), s.sum[:]) {
			return changed
		}
	}
	return nil
}
