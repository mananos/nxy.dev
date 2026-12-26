package pi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// What Pi only loads of the .pi of a folder it trusts.
var protected = []string{"settings.json", "mcp.json", "extensions", "skills", "prompts", "themes", "SYSTEM.md", "APPEND_SYSTEM.md"}

// RunsCode reports whether one of what Protected names can run code: settings,
// which name what to load and launch, MCP servers, extensions and skills.
func RunsCode(name string) bool {
	switch name {
	case ".pi/settings.json", ".pi/mcp.json", ".pi/extensions", ".pi/skills":
		return true
	}
	// the skills of dir and of the folders above, these by their whole path
	return strings.HasSuffix(filepath.ToSlash(name), ".agents/skills")
}

// Protected is what dir brings that Pi only loads with trust: the entries of its
// .pi, and the .agents/skills of it and of the folders above. Those of dir are
// named from it, the others by their whole path.
func Protected(dir string) []string {
	current, err := realDir(dir)
	if err != nil {
		return nil
	}
	var found []string
	for _, name := range protected {
		if exists(filepath.Join(current, ".pi", name)) {
			found = append(found, ".pi/"+name)
		}
	}
	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	// the skills of the person are theirs
	own := filepath.Join(home, ".agents", "skills")
	for first := true; ; first = false {
		skills := filepath.Join(current, ".agents", "skills")
		if exists(skills) && !platform.SamePath(skills, own) {
			if first {
				found = append(found, ".agents/skills")
			} else {
				found = append(found, skills)
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return found
		}
		current = parent
	}
}

// Decided is what the Pi of the person already decided about dir: what its
// trust.json says of the nearest folder, or else its defaultProjectTrust. A file
// that cannot be read decides nothing, and nothing is written there.
func Decided(dir string) (trusted, ok bool) {
	agent := agentDir(nil)
	current, err := realDir(dir)
	if agent == "" || err != nil {
		return false, false
	}
	var saved map[string]*bool // a null is no decision
	if readJSON(filepath.Join(agent, "trust.json"), &saved) {
		keys := map[string]bool{}
		for folder, decision := range saved {
			if decision != nil {
				keys[platform.FolderKey(folder)] = *decision
			}
		}
		for {
			if trusted, ok = keys[platform.FolderKey(current)]; ok {
				return trusted, true
			}
			parent := filepath.Dir(current)
			if parent == current {
				break
			}
			current = parent
		}
	}
	var settings struct {
		Default any `json:"defaultProjectTrust"`
	}
	readJSON(filepath.Join(agent, "settings.json"), &settings)
	switch settings.Default {
	case "always":
		return true, true
	case "never":
		return false, true
	}
	return false, false
}

// realDir is the real location of dir.
func realDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// readJSON reads into v the file at path, with or without a BOM.
func readJSON(path string, v any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(bytes.TrimPrefix(data, []byte("\ufeff")), v) == nil
}
