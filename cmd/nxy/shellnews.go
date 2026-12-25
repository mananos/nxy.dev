package main

import (
	"os"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// trialVersion is the version in use if it is not a final one, or empty.
func trialVersion() string {
	if v := version.Version; !version.Stable(v) && version.Compare(v, "0.0.0-beta.0") >= 0 {
		return v
	}
	return ""
}

// newsAllowed reports whether the config lets the shell look for new versions
// by itself: either of these files saying no is enough.
func newsAllowed(configs ...string) bool {
	for _, path := range configs {
		doc, _, err := platform.ReadJSONDoc(path)
		if err != nil || doc == nil {
			continue
		}
		if on, _ := doc.Get("shell", "updates"); on == false {
			return false
		}
	}
	return true
}

// installedShell is the folder of the shell this program is installed in.
func installedShell() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	return update.At(exe)
}
