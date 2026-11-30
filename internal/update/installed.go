package update

import (
	"os"
	"path/filepath"

	"github.com/mananos/nxy.dev/v2/internal/version"
)

// Newest returns the highest version installed in binDir (binDir/<v>/nxy[.exe]) and the path of
// its binary; empty when there is none. Folders that are not versions or hold no binary are ignored.
func Newest(binDir, goos string) (string, string) {
	name := "nxy"
	if goos == "windows" {
		name += ".exe"
	}
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return "", ""
	}
	best, bestPath := "", ""
	for _, e := range entries {
		if !e.IsDir() || version.Compare(e.Name(), "0.0.0") < 0 {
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
