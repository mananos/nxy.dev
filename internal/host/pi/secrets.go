package pi

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// What holds keys is told by its name, with no care for capitals: these folders
// and whatever is in them, and these files.
var (
	secretFolders = []string{".ssh", ".aws", ".azure", ".kube"}
	secretFiles   = []string{".env", "auth.json", ".credentials.json", "web-search.json"}
	// an .env.* that ends so is a template, with no keys in it
	templates = []string{".example", ".sample", ".template", ".dist"}
)

// nameOf is a name of a path as it is compared. Windows opens the same file
// with dots or spaces at the end, and with the name of a stream after a colon.
func nameOf(name string) string {
	if runtime.GOOS == "windows" && name != "." && name != ".." {
		name, _, _ = strings.Cut(name, ":")
		name = strings.TrimRight(name, ". ")
	}
	return strings.ToLower(name)
}

// secretPath reports whether the absolute path, as written, is of keys. A
// folder "gcloud" is, and a file of that name is the program.
func secretPath(path string) bool {
	path = filepath.Clean(path)
	parts := strings.Split(filepath.ToSlash(path[len(filepath.VolumeName(path)):]), "/")
	for i, part := range parts {
		name := nameOf(part)
		if slices.Contains(secretFolders, name) {
			return true
		}
		if name != "gcloud" {
			continue
		}
		if i < len(parts)-1 {
			return true
		}
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return true
		}
	}
	name := nameOf(parts[len(parts)-1])
	if slices.Contains(secretFiles, name) || strings.HasSuffix(name, ".pem") || strings.HasSuffix(name, ".key") {
		return true
	}
	return strings.HasPrefix(name, ".env.") &&
		!slices.ContainsFunc(templates, func(end string) bool { return strings.HasSuffix(name, end) })
}

// HoldsKeys reports whether the file at the absolute path is one with keys, by
// its name or by that of the file it leads to. One that cannot be told is.
func HoldsKeys(path string) bool {
	secret, err := leadsToSecret(path)
	return secret || err != nil
}

// leadsToSecret reports whether the absolute path is of keys by its name or by
// that of the file it leads to. It fails if that file cannot be told.
func leadsToSecret(path string) (bool, error) {
	if secretPath(path) {
		return true, nil
	}
	real, err := realFile(path)
	if err != nil {
		return false, err
	}
	if secretPath(real) {
		return true, nil
	}
	// this one also gives the long name of a short one of Windows
	long, err := filepath.EvalSymlinks(path)
	return err == nil && secretPath(long), nil
}

// afternoon is where a screenshot of macOS has a narrow no-break space.
var afternoon = regexp.MustCompile(`(?i) (AM|PM)\.`)

// secretVariant reports whether some of the other names that the read of Pi
// tries for a path that does not exist is of keys. They are looked at always:
// only one that exists can lead anywhere else.
func secretVariant(path string) (bool, error) {
	curly := strings.ReplaceAll(path, "'", "\u2019")
	// there is no normalizing to NFD without another module: every decomposed
	// name that could be the one asked for counts
	others := []string{afternoon.ReplaceAllString(path, "\u202f${1}."), curly}
	others = append(append(others, decomposed(path)...), decomposed(curly)...)
	for _, other := range others {
		if secret, err := leadsToSecret(other); secret || err != nil {
			return secret, err
		}
	}
	return false, nil
}

// decomposed are the paths there are where a name of the absolute path that has
// a letter with accent is taken for one that has them apart from their letters.
func decomposed(path string) []string {
	volume := filepath.VolumeName(path)
	found := []string{volume + string(filepath.Separator)}
	taken := false
	for _, part := range strings.Split(filepath.ToSlash(path[len(volume):]), "/") {
		if part == "" {
			continue
		}
		accented := strings.ContainsFunc(part, func(r rune) bool { return r >= 0xc0 })
		var next []string
		for _, dir := range found {
			exact := filepath.Join(dir, part)
			if _, err := os.Lstat(exact); err == nil {
				next = append(next, exact)
			}
			if !accented {
				continue
			}
			entries, _ := os.ReadDir(dir) // what cannot be listed has no name to give
			for _, e := range entries {
				if name := e.Name(); name != part && strings.ContainsFunc(name, apart) {
					next, taken = append(next, filepath.Join(dir, name)), true
				}
			}
		}
		found = next
	}
	if !taken {
		return nil
	}
	return found
}

// apart reports whether the rune is one that decomposed names have: a mark, or a
// jamo of Hangul.
func apart(r rune) bool { return unicode.Is(unicode.M, r) || r >= 0x1100 && r <= 0x11ff }

// secretFile reports whether the path of a tool, read as Pi reads it working in
// dir, is of a file with keys.
func secretFile(dir, raw string) (bool, error) {
	path, err := piPath(dir, raw)
	if err != nil {
		return false, err
	}
	return leadsToSecret(path)
}

// reads reports whether the tool only reads or searches.
func reads(tool string) bool {
	return tool == "read" || tool == "grep" || tool == "find" || tool == "ls"
}

// blockedWhy says why a tool that works on a path cannot run, or "" if it can.
func blockedWhy(w *words.Words, dir, tool string, input json.RawMessage) string {
	unknown := w.Say("pi.blocked.unknown")
	var in map[string]json.RawMessage
	if json.Unmarshal(input, &in) != nil {
		return unknown
	}
	var raw string
	if value, ok := in["path"]; ok && json.Unmarshal(value, &raw) != nil {
		return unknown
	}
	if raw == "" {
		if tool == "read" || editing(tool) {
			return "" // there is no file: Pi refuses it
		}
		raw = "."
	}
	secret, err := secretFile(dir, raw)
	if tool == "read" && !secret && err == nil {
		var path string
		if path, err = piPath(dir, raw); err == nil {
			secret, err = secretVariant(path)
		}
	}
	switch {
	case err != nil:
		return unknown
	case secret:
		return w.Say("pi.blocked.secrets", "file", raw)
	}
	return ""
}

// secretArgument is the file with keys that some text of the input of a tool
// names, or "".
func secretArgument(dir string, input json.RawMessage) string {
	var in any
	if json.Unmarshal(input, &in) != nil {
		return namedSecret(dir, string(input))
	}
	var walk func(v any) string
	walk = func(v any) string {
		switch v := v.(type) {
		case string:
			return namedSecret(dir, v)
		case []any:
			for _, e := range v {
				if found := walk(e); found != "" {
					return found
				}
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if found := walk(v[k]); found != "" {
					return found
				}
			}
		}
		return ""
	}
	return walk(in)
}

var (
	quotes = strings.NewReplacer(`"`, "", `'`, "", "`", "")
	// what a shell drops of a word: quotes and backslashes
	bare = strings.NewReplacer(`"`, "", `'`, "", "`", "", `\`, "")
)

// between reports whether the rune parts two words of a command: spaces,
// operators, redirections, braces and assignments.
func between(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(";&|()<>{},=", r)
}

// namedSecret is the file with keys that the command names, as written there, or
// "". It does not run a shell: what is built while running is not seen.
func namedSecret(dir, command string) string {
	// a backslash escapes in a shell and parts folders in Windows: both are read
	for _, text := range []string{bare.Replace(command), quotes.Replace(command)} {
		for _, word := range strings.FieldsFunc(text, between) {
			for _, w := range pieces(word) {
				if found := secretWord(dir, w); found != "" {
					return found
				}
			}
		}
	}
	return ""
}

// pieces are what a word may name: itself, and what follows a colon, an at or a
// short option.
func pieces(word string) []string {
	out := []string{word}
	if strings.ContainsAny(word, ":@") {
		out = append(out, strings.FieldsFunc(word, func(r rune) bool { return r == ':' || r == '@' })...)
	}
	if len(word) > 2 && word[0] == '-' {
		out = append(out, word[2:])
	}
	return out
}

func secretWord(dir, word string) string {
	// looking at a network path may hang: only its name counts
	if strings.HasPrefix(word, "//") || strings.HasPrefix(word, `\\`) {
		if secretPath(word) {
			return word
		}
		return ""
	}
	if strings.ContainsAny(word, "*?[") {
		if found := secretMatch(dir, word); found != "" {
			return found
		}
	}
	path, err := piPath(dir, word)
	if err != nil {
		path = word
	}
	// a word that is no path gives an error, and names nothing; an at before
	// it is not part of the name
	if secret, _ := leadsToSecret(path); secret {
		return strings.TrimPrefix(word, "@")
	}
	return ""
}

// secretMatch is the first file with keys that the pattern matches, as a shell
// does: a name that starts with a dot only matches a pattern that does too.
func secretMatch(dir, word string) string {
	pattern := strings.ReplaceAll(word, "[!", "[^")
	home := pattern == "~" || strings.HasPrefix(pattern, "~/")
	relative := !home && !filepath.IsAbs(pattern)
	switch {
	case home:
		user, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		pattern = filepath.Join(strings.ReplaceAll(user, "[", "[[]"), pattern[1:])
	case relative:
		pattern = filepath.Join(strings.ReplaceAll(dir, "[", "[[]"), pattern)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return ""
	}
	wanted := strings.Split(filepath.ToSlash(filepath.Clean(pattern)), "/")
	hidden := func(match string) bool {
		got := strings.Split(filepath.ToSlash(match), "/")
		for i := 1; i <= min(len(got), len(wanted)); i++ {
			if strings.HasPrefix(got[len(got)-i], ".") && !strings.HasPrefix(wanted[len(wanted)-i], ".") {
				return true
			}
		}
		return false
	}
	for _, match := range matches {
		if hidden(match) {
			continue
		}
		if secret, _ := leadsToSecret(match); !secret {
			continue
		}
		if relative {
			if short, err := filepath.Rel(dir, match); err == nil {
				match = short
			}
		}
		return filepath.ToSlash(match)
	}
	return ""
}

// grepMark parts the file from the line number in a line of the grep of Pi: a
// match or a line of its context.
var grepMark = regexp.MustCompile(`:\d+: |-\d+- `)

// hideSecrets takes out of the output of grep the lines of files with keys and
// says which ones they were. A line that cannot be read is taken out too.
func hideSecrets(w *words.Words, dir string, input json.RawMessage, output string) string {
	raw, _ := fieldOf(input, "path")
	if raw == "" {
		raw = "."
	}
	base, err := piPath(dir, raw)
	if err != nil {
		return w.Say("pi.search.unchecked")
	}
	// of a single file, grep gives only its name
	if info, err := os.Stat(base); err == nil && !info.IsDir() {
		base = filepath.Dir(base)
	}
	var kept, hidden []string
	for _, l := range strings.Split(output, "\n") {
		marks := grepMark.FindAllStringIndex(l, -1)
		if len(marks) == 0 {
			if l == "" || l == "No matches found" || strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
				kept = append(kept, l)
			}
			continue
		}
		// a name may hold a mark: every file that exists up to one is checked
		file := ""
		for i, mark := range marks {
			name := l[:mark[0]]
			path := filepath.Join(base, filepath.FromSlash(name))
			if i > 0 {
				if _, err := os.Lstat(path); err != nil {
					continue
				}
			}
			if secret, err := leadsToSecret(path); secret || err != nil {
				file = name
				break
			}
		}
		switch {
		case file == "":
			kept = append(kept, l)
		case !slices.Contains(hidden, file):
			hidden = append(hidden, file)
		}
	}
	out := strings.Join(kept, "\n")
	if len(hidden) == 0 {
		return out
	}
	note := w.Say("pi.search.hidden", "files", strings.Join(hidden, ", "))
	if out = strings.TrimRight(out, "\n"); out == "" {
		return note
	}
	return out + "\n\n" + note
}
