package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/version"
)

// Plugin is the installed nxy plugin.
type Plugin struct {
	Name    string // nxy@<marketplace>, as claude takes it
	Version string
}

// ownRepo is the repository whose main branch publishes the plugin.
const ownRepo = "mananos/nxy.dev"

// pasteable is a marketplace name that every shell takes as one plain word.
var pasteable = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// InstalledPlugin is the nxy plugin that Claude Code uses in projectDir, the one
// installed for that project before the one of the user. Only the one that comes
// from ownRepo counts, as of another origin it is not known what it publishes.
// Read-only; any error means false.
func InstalledPlugin(home, projectDir string) (Plugin, bool) {
	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" {
		config = filepath.Join(home, ".claude")
	}
	var installed struct {
		Plugins map[string][]struct {
			Scope       string `json:"scope"`
			ProjectPath string `json:"projectPath"`
			Version     string `json:"version"`
		} `json:"plugins"`
	}
	var markets map[string]struct {
		Source struct {
			Source string `json:"source"`
			Repo   string `json:"repo"`
			Ref    string `json:"ref"`
		} `json:"source"`
	}
	if !readJSON(filepath.Join(config, "plugins", "installed_plugins.json"), &installed) ||
		!readJSON(filepath.Join(config, "plugins", "known_marketplaces.json"), &markets) {
		return Plugin{}, false
	}
	var found Plugin
	best := 0
	for name, entries := range installed.Plugins {
		market, ok := strings.CutPrefix(name, "nxy@")
		if !ok || !pasteable.MatchString(market) {
			continue
		}
		from := markets[market].Source
		if from.Source != "github" || !strings.EqualFold(from.Repo, ownRepo) || (from.Ref != "" && from.Ref != "main") {
			continue
		}
		for _, e := range entries {
			rank := 0
			switch {
			case e.Scope == "user":
				rank = 1
			case sameDir(e.ProjectPath, projectDir):
				rank = 2
			}
			// between two of the same rank, the name decides, not the order of the map
			if version.Compare(e.Version, "0.0.0-beta.0") >= 0 && (rank > best || (rank == best && rank > 0 && name < found.Name)) {
				found, best = Plugin{name, e.Version}, rank
			}
		}
	}
	return found, best > 0
}

func readJSON(path string, v any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, v) == nil
}

func sameDir(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
