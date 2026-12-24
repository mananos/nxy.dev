package pi

import (
	"encoding/json"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// searchStatus is the reserved key of the status the extension sends with the
// programs that the tools that search did not find.
const searchStatus = "nxy:faltan"

// Told is what was already said once to the person. The Sessions of one shell
// share it; its zero value has said nothing.
type Told struct {
	mu   sync.Mutex
	said map[string]bool
}

// news returns the names that were not said yet, and takes them as said.
func (t *Told) news(names []string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.said == nil {
		t.said = map[string]bool{}
	}
	var out []string
	for _, name := range names {
		if !t.said[name] {
			t.said[name] = true
			out = append(out, name)
		}
	}
	return out
}

// searchProgram is one that a tool of Pi runs: the key of what does not work
// without it and how it is installed.
type searchProgram struct {
	name, lost   string
	winget, brew string
	linux        map[string]string // the package, by package manager
	page         string
}

// searchPrograms is in the order they are told.
var searchPrograms = []string{"rg", "fd"}

var programs = map[string]searchProgram{
	"rg": {
		name: "ripgrep", lost: "pi.search.lost.rg",
		winget: "BurntSushi.ripgrep.MSVC", brew: "ripgrep",
		linux: map[string]string{"apt": "ripgrep", "dnf": "ripgrep", "pacman": "ripgrep", "zypper": "ripgrep", "apk": "ripgrep"},
		page:  "https://github.com/BurntSushi/ripgrep#installation",
	},
	"fd": {
		name: "fd", lost: "pi.search.lost.fd",
		winget: "sharkdp.fd", brew: "fd",
		linux: map[string]string{"apt": "fd-find", "dnf": "fd-find", "pacman": "fd", "zypper": "fd", "apk": "fd"},
		page:  "https://github.com/sharkdp/fd#installation",
	},
}

// packageManagers are those of Linux, with how each one installs.
var packageManagers = []struct{ name, install string }{
	{"apt", "sudo apt install "},
	{"dnf", "sudo dnf install "},
	{"pacman", "sudo pacman -S "},
	{"zypper", "sudo zypper install "},
	{"apk", "sudo apk add "},
}

// packageManager is the one of this Linux, or empty.
func packageManager() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	for _, m := range packageManagers {
		if _, err := exec.LookPath(m.name); err == nil {
			return m.name
		}
	}
	return ""
}

// installCommand is what installs p on the system goos with the package manager
// of its Linux, or empty if nxy knows of none.
func installCommand(goos, manager string, p searchProgram) string {
	switch goos {
	case "windows":
		return "winget install " + p.winget
	case "darwin":
		return "brew install " + p.brew
	case "linux":
		for _, m := range packageManagers {
			if m.name == manager {
				return m.install + p.linux[manager]
			}
		}
	}
	return ""
}

// searchNotice says what is not going to work without the missing programs and
// how to install them, each command on a line of its own. Empty if none is.
func searchNotice(w *words.Words, goos, manager string, missing []string) string {
	var out []string
	for _, key := range searchPrograms {
		if !slices.Contains(missing, key) {
			continue
		}
		p := programs[key]
		how, command := "pi.search.install", installCommand(goos, manager, p)
		if command == "" {
			how, command = "pi.search.page", p.page
		}
		out = append(out, w.Say("pi.search.missing", "name", p.name, "lost", w.Say(p.lost), "how", w.Say(how)), chat.Command+command)
	}
	if out == nil {
		return ""
	}
	return strings.Join(append(out, w.Say("pi.search.reopen")), "\n")
}

// missingPrograms warns of the programs the extension did not find, of those
// that were not told yet.
func (s *Session) missingPrograms(status string) {
	var missing []string
	if json.Unmarshal([]byte(status), &missing) != nil {
		return
	}
	missing = slices.DeleteFunc(missing, func(name string) bool { _, ok := programs[name]; return !ok })
	if text := searchNotice(s.opts.Words, runtime.GOOS, packageManager(), s.opts.Told.news(missing)); text != "" {
		s.emit(chat.Event{Type: chat.Notice, Level: "warning", Text: text})
	}
}
