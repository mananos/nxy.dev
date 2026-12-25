package update

import (
	"os"
	"path/filepath"

	"github.com/mananos/nxy.dev/v2/internal/version"
)

// exeName is the name of the program on that system.
func exeName(goos string) string {
	if goos == "windows" {
		return "nxy.exe"
	}
	return "nxy"
}

// Newest returns the highest version installed in binDir (binDir/<v>/nxy[.exe]) and the path of
// its binary; empty when there is none. Folders that are not versions, are betas or hold no binary
// are ignored: the plugin's hooks run what this picks.
func Newest(binDir, goos string) (string, string) {
	name := exeName(goos)
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return "", ""
	}
	best, bestPath := "", ""
	for _, e := range entries {
		if !e.IsDir() || version.Compare(e.Name(), "0.0.0") < 0 || version.Beta(e.Name()) {
			continue
		}
		p := filepath.Join(binDir, e.Name(), name)
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			continue
		}
		if best == "" || version.Compare(e.Name(), best) > 0 {
			best, bestPath = e.Name(), p
		}
	}
	return best, bestPath
}
