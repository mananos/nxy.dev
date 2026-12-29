package archtest

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// shellPackages take every text the person reads from internal/words.
var shellPackages = []string{"internal/shell/render", "internal/shell/canvas", "internal/shell/brand", "internal/app/shell", "internal/app/conversation",
	"internal/app/brief", "internal/picture", "internal/session", "internal/store/sessions", "internal/host/pi", "internal/terminal", "internal/update", "internal/kit"}

// shellFiles are the files of cmd/nxy that are the shell: the rest of the
// command is of the plugin, whose texts are its own.
const shellFiles = "cmd/nxy/shell*.go"

// adapter is the one that talks to Pi: most of its literals are names of the
// protocol, of files or of tools, so only those that read as a text count.
const adapter = "internal/host/pi"

// updater asks GitHub: as in the adapter, only what reads as a text counts.
const updater = "internal/update"

// installer runs Node and npm: the same.
const installer = "internal/kit"

// prose is how a text of the adapter or of its extension is told: two words in
// a row, a capital followed by small letters, or a letter or mark of Spanish. A
// key of the catalog counts too, to be checked.
var prose = regexp.MustCompile(`\p{L}[,.:;!?]? +\p{L}|^\P{L}*\p{Lu}\p{Ll}|[áéíóúñÁÉÍÓÚÑ¿¡«»]|^(pi|shell|sessions?|conversation|update|kit)\.`)

// tsToken is a comment or a literal of TypeScript, and interpolation what a
// template fills in.
var (
	tsToken       = regexp.MustCompile("//[^\n]*|/\\*[\\s\\S]*?\\*/|\"(?:\\\\.|[^\"\\\\\n])*\"|'(?:\\\\.|[^'\\\\\n])*'|`(?:\\\\[\\s\\S]|[^`\\\\])*`")
	interpolation = regexp.MustCompile(`\$\{[^}]*\}`)
)

// extensionProblems are the loose texts of an extension, its comments aside.
func extensionProblems(src string) []string {
	var problems []string
	for _, token := range tsToken.FindAllString(src, -1) {
		if token[0] == '/' {
			continue
		}
		s := interpolation.ReplaceAllString(token[1:len(token)-1], "")
		if hasWords(s) && prose.MatchString(s) {
			problems = append(problems, fmt.Sprintf("a text in the code: %q", s))
		}
	}
	return problems
}

// notTexts are the literals with letters that nobody reads as a text, each with
// why it is here. One that is no longer in the code is to be removed.
var notTexts = map[string]string{
	"Claude":        "name of a provider, the same in every language",
	"Exa":           "name of a searcher, the same in every language",
	"bash":          "name of a tool",
	"no-index":      "why codegraph cannot answer, a code",
	"index":         "name of a folder",
	"node_modules":  "name of a folder",
	"bin":           "name of a folder",
	"Accept":        "header of a request",
	"User-Agent":    "header of a request",
	"Retry-After":   "header of a reply",
	"command":       "field of the input of a tool",
	"path":          "field of the input of a tool",
	"file_path":     "field of the input of a tool",
	"url":           "field of the input of a tool",
	"pattern":       "field of the input of a tool",
	"warning":       "level of a notice",
	"error":         "level of a notice",
	"note":          "level of a notice",
	"]PX^_":         "bytes after ESC that start a string to the terminal",
	"k":             "unit of tokens, the same in every language",
	"M":             "unit of tokens, the same in every language",
	"model":         "name of a command",
	"effort":        "name of a command",
	"help":          "name of a command",
	"login":         "name of a command",
	"sessions":      "name of a command",
	"rename":        "name of a command",
	"exit":          "name of a command",
	"update":        "name of a command",
	"memory":        "name of a command",
	".jsonl":        "end of the name of a file",
	".lock":         "end of the name of a file",
	".summary.json": "end of the name of a file",
	"windows":       "name of a system",
	"proyecto":      "name of a folder on disk, part of the path",
	"CON":           "file name Windows keeps for a device",
	"PRN":           "file name Windows keeps for a device",
	"AUX":           "file name Windows keeps for a device",
	"NUL":           "file name Windows keeps for a device",
	"COM":           "file name Windows keeps for a device",
	"LPT":           "file name Windows keeps for a device",

	`^/[\p{L}\p{N}_.:-]+$`: "pattern of a command",
	"m":                    "end of an order to the terminal that changes the style",

	"pi install npm:pi-claude-bridge@":     "command that installs a package in Pi",
	"pi install npm:pi-web-access@":        "command that installs a package in Pi",
	"Error: ":                              "start of a line of web_search, matched against",
	"\n## Query: ":                         "heading of a result of web_search, matched against",
	"**Sources:**":                         "heading of a result of web_search, matched against",
	": Error - ":                           "line of a page that fetch_content could not read, matched against",
	`<skill name="`:                        "start of a message Pi expanded from a skill, matched against",
	"winget install ":                      "command that installs a program",
	"brew install ":                        "command that installs a program",
	"sudo apt install ":                    "command that installs a program",
	"sudo dnf install ":                    "command that installs a program",
	"sudo pacman -S ":                      "command that installs a program",
	"sudo zypper install ":                 "command that installs a program",
	"sudo apk add ":                        "command that installs a program",
	"BurntSushi.ripgrep.MSVC":              "name of a package",
	"No matches found":                     "what the grep of Pi says, to be recognized",
	"No files found matching pattern":      "what the find of Pi says, to be recognized",
	"NoDefaultCurrentDirectoryInExePath=1": "variable of the environment of Windows",
	"no se puede saber qué archivo es":     "error that is never shown: nxy blocks or asks instead",

	"Node":                          "name of a program",
	"Pi":                            "name of a program",
	"NXY_PI":                        "variable of the environment",
	"check":                         "name of an option",
	"lang":                          "name of an option and field of the config",
	"continue":                      "name of an option",
	"resume":                        "name of an option",
	"no-ask":                        "name of an option",
	"trust":                         "name of an option",
	"trust.json":                    "name of a file",
	"web.json":                      "name of a file",
	"searcher":                      "field of the config",
	"sound_done":                    "key of the config",
	"sound_failed":                  "key of the config",
	"sound_waiting":                 "key of the config",
	"sound_after":                   "key of the config",
	"context_notice":                "key of the config",
	"missing":                       "state of the search of the web",
	"broken":                        "state of the search of the web",
	"web-access":                    "what Supply knows the search of the web by",
	"es":                            "a language",
	"en":                            "a language",
	"auto":                          "value of shell.searcher",
	"stable":                        "a channel",
	"beta":                          "a channel",
	"key":                           "what a searcher needs",
	"account":                       "what a searcher needs",
	"server":                        "what a searcher needs",
	"pi-web-access":                 "name of a package",
	"shell.sound_":                  "start of the fields of the tones",
	"soft":                          "tone of a sound",
	"low":                           "tone of a sound",
	"double":                        "tone of a sound",
	"config":                        "name of a command",
	"shell.":                        "start of the fields of the shell in the config",
	"allowed":                       "field of web.json",
	"offered":                       "field of web.json",
	"h":                             "name of an option",
	"shell":                         "section of the config",
	"animation":                     "key of the config",
	"trim":                          "key of the config",
	"sound":                         "key of the config",
	"updates":                       "key of the config",
	"web":                           "key of the config",
	"nxy shell: %s\n":               "name of the command before what it says",
	`\d+(\.\d+)+`:                   "pattern of a version",
	"--copy":                        "option of nxy doctor",
	"--version":                     "argument of git",
	"nxy doctor · ":                 "name of the command before the system, in what is copied",
	"nxy doctor: %s\n":              "name of the command before what it says",
	"nxy shell --check":             "command that fixes what is missing",
	"nxy update":                    "command that updates nxy",
	"git":                           "name of a program",
	"npm i -g ":                     "command that installs a program",
	"pi":                            "name of the engine, saved with the chat",
	"NO_COLOR":                      "variable of the environment",
	"COLORTERM":                     "variable of the environment",
	"TERM":                          "variable of the environment",
	"dumb":                          "value of TERM",
	"truecolor":                     "value of COLORTERM",
	"24bit":                         "value of COLORTERM",
	"kernel32.dll":                  "library of Windows",
	"ReadConsoleInputW":             "function of Windows",
	"GetNumberOfConsoleInputEvents": "function of Windows",
	"compact":                       "name of a command",
	"copy":                          "name of a command",
	"mode":                          "name of a command and key of the config",
	"SSH_TTY":                       "variable of the environment",
	"SSH_CONNECTION":                "variable of the environment",
	"WAYLAND_DISPLAY":               "variable of the environment",
	"DISPLAY":                       "variable of the environment",
	"\x1b]52;c;":                    "start of the order that gives the terminal a text for the clipboard",
	"darwin":                        "name of a system",
	"pbcopy":                        "program of the clipboard",
	"wl-copy":                       "program of the clipboard",
	"xclip":                         "program of the clipboard",
	"pbpaste":                       "program of the clipboard",
	"wl-paste":                      "program of the clipboard",
	"--no-newline":                  "argument of wl-paste",
	"--type":                        "argument of wl-paste",
	"text":                          "argument of wl-paste",
	"--primary":                     "argument of wl-paste",
	"primary":                       "argument of xclip",
	"-o":                            "argument of xclip",
	"Nothing is copied":             "what wl-paste says with nothing to read",
	"No selection":                  "what wl-paste says with nothing to read",
	"not available":                 "what xclip says with no text to read",
	"linux":                         "name of a system",
	"-selection":                    "argument of xclip",
	"clipboard":                     "argument of xclip",
	"--list-types":                  "argument of wl-paste",
	"-t":                            "argument of xclip",
	"TARGETS":                       "what xclip is asked for to know the types",
	"UTF8_STRING":                   "type of a text in X11",
	"STRING":                        "type of a text in X11",
	"TEXT":                          "type of a text in X11",
	"text/plain":                    "type of a text",
	"wl-clipboard":                  "name of a package",
	"WT_SESSION":                    "variable of the environment of Windows Terminal",
	"PNG":                           "name of a format of the clipboard of Windows",
	"RegisterClipboardFormatW":      "function of Windows",
	"user32.dll":                    "library of Windows",
	"OpenClipboard":                 "function of Windows",
	"EmptyClipboard":                "function of Windows",
	"SetClipboardData":              "function of Windows",
	"GetClipboardData":              "function of Windows",
	"IsClipboardFormatAvailable":    "function of Windows",
	"GlobalSize":                    "function of Windows",
	"CloseClipboard":                "function of Windows",
	"GlobalAlloc":                   "function of Windows",
	"GlobalFree":                    "function of Windows",
	"GlobalLock":                    "function of Windows",
	"GlobalUnlock":                  "function of Windows",
	"RtlMoveMemory":                 "function of Windows",
	"GetAsyncKeyState":              "function of Windows",
	"GetConsoleTitleW":              "function of Windows",
	"SetConsoleTitleW":              "function of Windows",
	"GetConsoleWindow":              "function of Windows",
	"GetCurrentConsoleFont":         "function of Windows",
	"GetClientRect":                 "function of Windows",
	"GetSystemMetrics":              "function of Windows",
	"SetThreadDpiAwarenessContext":  "function of Windows",
	"ConsoleWindowClass":            "class of a window of Windows",
	"winmm.dll":                     "library of Windows",
	"PlaySoundW":                    "function of Windows",
	"RIFF":                          "mark of a WAV file",
	"WAVEfmt ":                      "mark of a WAV file",
	"data":                          "mark of a WAV file",

	"image/png":         "type of an image",
	"image/jpeg":        "type of an image",
	"image/gif":         "type of an image",
	"image/webp":        "type of an image",
	"image/bmp":         "type of an image",
	"\x89PNG\r\n\x1a\n": "mark of a PNG file",
	"GIF87a":            "mark of a GIF file",
	"GIF89a":            "mark of a GIF file",
	"WEBP":              "mark of a WebP file",
	"VP8 ":              "mark of a WebP file",
	"VP8L":              "mark of a WebP file",
	"VP8X":              "mark of a WebP file",
	"BM":                "mark of a BMP file",
	"Exif\x00\x00":      "mark of the EXIF of a JPEG",
	"nxy-shell-image-":  "start of the name of a folder",
	"image-%d%s":        "name of a file",
	".png":              "end of the name of a file",
	".jpg":              "end of the name of a file",
	".gif":              "end of the name of a file",
	".webp":             "end of the name of a file",
	"xdg-open":          "program that opens a file",
	"II":                "byte order of an EXIF",
	"MM":                "byte order of an EXIF",

	`^#{1,6}\s+(.*)$`:           "pattern of markdown",
	`^(\s*)[-*+]\s+(.*)$`:       "pattern of markdown",
	`^(\s*\d{1,9}[.)]\s+)(.*)$`: "pattern of markdown",
	"^\\s*(```|~~~)":            "pattern of markdown",
	`^\s{0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`: "pattern of markdown",
	`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`:          "pattern of markdown",
	"http://":  "start of a web address",
	"https://": "start of a web address",
	"mailto:":  "start of a mail address",

	`^\\(msys|cygwin)-[0-9a-f]+-pty[0-9]+-(from|to)-master$`: "name of the pipe of a terminal of Git Bash",

	"--lang":           "option of nxy update",
	"--channel":        "option of nxy update",
	"--back":           "option of nxy update",
	"--setup":          "option of nxy update",
	"--no-path":        "option of nxy update",
	"-h":               "option of nxy update",
	"--help":           "option of nxy update",
	"0.0.0-beta.0":     "the lowest version",
	"s":                "answer that accepts",
	"sí":               "answer that accepts",
	"y":                "answer that accepts",
	"yes":              "answer that accepts",
	"nxy update: %s\n": "name of the command before what it says",
	`powershell -c "irm https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.ps1 | iex"`: "command that installs nxy",
	"curl -fsSL https://raw.githubusercontent.com/mananos/nxy.dev/main/install/nxy.sh | sh":            "command that installs nxy",
}

var (
	verbs    = regexp.MustCompile(`%[-+# 0-9.*]*[a-zA-Z]`)
	orders   = regexp.MustCompile("\x1b\\[[?<>0-9;]*[A-Za-z]?")
	dataName = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
)

// hasWords reports whether a literal has letters that are not part of a format
// or of an order to the terminal.
func hasWords(s string) bool {
	s = orders.ReplaceAllString(verbs.ReplaceAllString(s, ""), "")
	return strings.ContainsFunc(s, unicode.IsLetter)
}

// literals collects the texts written in a file.
func literals(src string, into map[string]bool) {
	f, err := parser.ParseFile(token.NewFileSet(), "", src, 0)
	if err != nil {
		return // textProblems says it
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				into[s] = true
			}
		}
		return true
	})
}

// unusedKeys are the keys of a catalog that nothing names.
func unusedKeys(catalog map[string]string, written map[string]bool) []string {
	var unused []string
	for k := range catalog {
		base := strings.TrimSuffix(strings.TrimSuffix(k, ".one"), ".many")
		if !written[k] && !written[base] {
			unused = append(unused, k)
		}
	}
	slices.Sort(unused)
	return unused
}

// wantedData are the data a key asks for, in both languages; false if it is no key.
func wantedData(catalogs []map[string]string, key string) ([]string, bool) {
	var names []string
	for _, c := range catalogs {
		found := false
		for _, k := range []string{key, key + ".one", key + ".many"} {
			text, ok := c[k]
			if !ok {
				continue
			}
			found = true
			for _, m := range dataName.FindAllStringSubmatch(text, -1) {
				names = append(names, m[1])
			}
			if k != key {
				names = append(names, "n") // it is what chooses the form
			}
		}
		if !found {
			return nil, false
		}
	}
	slices.Sort(names)
	return slices.Compact(names), true
}

// textProblems is everything wrong with the literals of a file. used collects
// the exceptions that are in it. only, if there is one, leaves out the literals
// that do not match it.
func textProblems(src string, catalogs []map[string]string, used map[string]bool, only *regexp.Regexp) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	bad := func(n ast.Node, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("line %d: ", fset.Position(n.Pos()).Line)+fmt.Sprintf(format, args...))
	}
	literal := func(e ast.Expr) (string, bool) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(lit.Value)
		return s, err == nil
	}
	checked := map[ast.Expr]bool{} // keys and names of data of a call
	caused := map[ast.Expr]bool{}  // faults that are given their cause
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.Field:
			return n.Tag == nil
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			// what the adapter matches against is not shown
			if ok && only != nil && sel.Sel.Name == "MustCompile" {
				return false
			}
			if ok && sel.Sel.Name == "Because" {
				caused[sel.X] = true // seen before the fault inside it
			}
			if !ok || sel.Sel.Name != "Say" && sel.Sel.Name != "NewFault" || len(n.Args) == 0 {
				return true
			}
			key, ok := literal(n.Args[0])
			if !ok {
				if len(n.Args) > 1 {
					bad(n, "data for a key that is not written here")
				}
				return true
			}
			checked[n.Args[0]] = true
			want, ok := wantedData(catalogs, key)
			if !ok {
				bad(n, "no such key: %q", key)
				return true
			}
			var given []string
			if caused[n] {
				given = append(given, "cause")
			}
			for i := 1; i < len(n.Args); i += 2 {
				name, ok := literal(n.Args[i])
				if !ok || i+1 == len(n.Args) {
					bad(n, "%s: data go as pairs of a written name and a value", key)
					continue
				}
				checked[n.Args[i]] = true
				given = append(given, name)
			}
			slices.Sort(given)
			if !slices.Equal(given, want) {
				bad(n, "%s: given %v, it asks for %v", key, given, want)
			}
		case *ast.BasicLit:
			s, ok := literal(n)
			if !ok || checked[n] || !hasWords(s) || only != nil && !only.MatchString(s) {
				return true
			}
			if _, ok := notTexts[s]; ok {
				used[s] = true
				return true
			}
			switch want, ok := wantedData(catalogs, s); {
			case !ok:
				bad(n, "a text in the code: %q", s)
			case len(want) > 0:
				bad(n, "%s: without its data %v", s, want)
			}
		}
		return true
	})
	return problems
}

func TestShellTexts(t *testing.T) {
	var catalogs []map[string]string
	for _, lang := range []string{"es", "en"} {
		b, err := os.ReadFile(filepath.Join("..", "words", "locales", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var texts map[string]string
		if err := json.Unmarshal(b, &texts); err != nil {
			t.Fatal(err)
		}
		catalogs = append(catalogs, texts)
	}
	used := map[string]bool{}
	written := map[string]bool{}
	// of the catalog itself, what it says of when something happens
	patterns := []string{shellFiles, "internal/words/when.go"}
	for _, pkg := range shellPackages {
		patterns = append(patterns, pkg+"/*.go")
	}
	for _, pattern := range patterns {
		files, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(pattern)))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in %s: %v", pattern, err)
		}
		var only *regexp.Regexp
		if pattern == adapter+"/*.go" || pattern == updater+"/*.go" || pattern == installer+"/*.go" {
			only = prose
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			literals(string(src), written)
			for _, p := range textProblems(string(src), catalogs, used, only) {
				t.Errorf("%s: %s", filepath.ToSlash(path), p)
			}
		}
	}
	extension, err := os.ReadFile(filepath.Join("..", "host", "pi", "extension", "nxy.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range extensionProblems(string(extension)) {
		t.Errorf("extension/nxy.ts: %s", p)
	}
	// the scripts of the installer say theirs before there is a binary;
	// TestInstallScripts holds them to the catalog
	for _, name := range []string{"nxy.sh", "nxy.ps1"} {
		for _, key := range installKey.FindAllString(readRepoFile(t, "install", name), -1) {
			written[key] = true
		}
	}
	for s := range notTexts {
		if !used[s] {
			t.Errorf("%q is in the list and not in the code", s)
		}
	}

	for _, k := range unusedKeys(catalogs[0], written) {
		t.Errorf("%s: nobody says it", k)
	}
	named := map[string]bool{}
	literals(`package p; var _ = []string{"a", "n"}`, named)
	if got := unusedKeys(map[string]string{"a": "", "b": "", "n.one": "", "n.many": ""}, named); !slices.Equal(got, []string{"b"}) {
		t.Errorf("unused keys: %v", got)
	}

	fake := []map[string]string{
		{"a": "hola {name}", "b": "chau", "c.c": "por {cause}", "n.one": "uno", "n.many": "{n}"},
		{"a": "hi {name}", "b": "bye", "c.c": "of {cause}", "n.one": "one", "n.many": "{n}"},
	}
	file := func(body string) string { return "package p\nfunc f() {\n" + body + "\n}" }
	good := `w.Say("a", "name", x); w.Say("b"); w.Say("n", "n", 2); words.NewFault("c.c").Because(err); _ = "b"; w.Say(k); _ = "\x1b[%dA · %d%%"`
	if p := textProblems(file(good), fake, map[string]bool{}, nil); len(p) > 0 {
		t.Errorf("good code: %v", p)
	}
	for name, bad := range map[string]string{
		"a loose text":            `_ = "Trabajando…"`,
		"one letter":              `_ = " y "`,
		"a text in a map":         `_ = map[int]string{1: "Frenado."}`,
		"no such key":             `w.Say("c")`,
		"missing datum":           `w.Say("a")`,
		"other datum":             `w.Say("a", "nombre", x)`,
		"extra datum":             `w.Say("b", "name", x)`,
		"plural without n":        `w.Say("n")`,
		"name without data":       `w.Say("a", "name")`,
		"key without data":        `_ = "a"`,
		"data for any key":        `w.Say(k, "name", x)`,
		"fault without its cause": `words.NewFault("c.c")`,
		"a cause it does not say": `words.NewFault("b").Because(err)`,
	} {
		if p := textProblems(file(bad), fake, map[string]bool{}, nil); len(p) == 0 {
			t.Errorf("%s: passes", name)
		}
	}
	if p := textProblems(file(`w.Say("b")`), []map[string]string{fake[0], {}}, map[string]bool{}, nil); len(p) == 0 {
		t.Error("a key of one language passes")
	}

	names := `_ = "prompt"; _ = "--mode"; _ = "auth.json"; _ = "extension_ui_response"`
	if p := textProblems(file(names), fake, map[string]bool{}, prose); len(p) > 0 {
		t.Errorf("names of the adapter: %v", p)
	}
	for _, bad := range []string{`_ = "no se muestra"`, `_ = "Frenado."`, `_ = "bloqueó"`, `_ = "pi.nobody"`} {
		if p := textProblems(file(bad), fake, map[string]bool{}, prose); len(p) == 0 {
			t.Errorf("%s: passes", bad)
		}
	}
	quiet := "// it isn't a \"text of the code\"\n/* 'nor this one' */ const a = \"nxy:faltan\" + 'ls' + `${a} ${b}`;"
	if p := extensionProblems(quiet); len(p) > 0 {
		t.Errorf("good extension: %v", p)
	}
	for _, bad := range []string{`x("no permission")`, `x('Stopped.')`, "x(`blocked: the user ${why}`)", `x("http://a", "no se")`} {
		if p := extensionProblems(bad); len(p) == 0 {
			t.Errorf("%s: passes", bad)
		}
	}
}
