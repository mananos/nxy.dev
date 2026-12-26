package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/host/claudecode"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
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

// pluginNotice is what to tell of the plugin of Claude Code used in project,
// when its memory format is older than the one of this shell and the last final
// version solves it; empty in any doubt. It only reads what Claude Code and the
// plugin have. shellDir is where what was told is noted.
func pluginNotice(ctx context.Context, shellDir, userDir, project string, said *words.Words) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	plugin, ok := claudecode.InstalledPlugin(home, project)
	if !ok {
		return ""
	}
	// an old plugin hands its calls to the newest program installed for it
	used := plugin.Version
	if v, _ := update.Newest(filepath.Join(userDir, "bin"), runtime.GOOS); v != "" && version.Compare(v, used) > 0 {
		used = v
	}
	stable := update.FromEnv().PluginNews(ctx, shellDir, used, sqlite.FormatSince, time.Now())
	if stable == "" {
		return ""
	}
	_, marketplace, _ := strings.Cut(plugin.Name, "@")
	return said.Say("shell.news.plugin", "plugin", used, "version", stable, "marketplace", marketplace, "name", plugin.Name)
}
