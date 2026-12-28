package update

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// The launchers are what typing nxy runs once the shell is installed: they stay
// the same from one version to the next, and run the one the state says.
//
//go:embed launcher/nxy.cmd
var launcherCmd string

//go:embed launcher/nxy.sh
var launcherSh string

// FailedEnv is how a launcher tells the copy it runs which version in use is
// missing or does not start.
const FailedEnv = "NXY_SHELL_FAILED"

// Owns reports whether the command is of the installed shell; the others are of
// the plugin.
func Owns(command string) bool {
	switch command {
	case shellName, "update", "config", "doctor", "version":
		return true
	}
	return false
}

// Launchers writes in dir/bin the launchers of the shell in dir, and leaves the
// ones that did not change. What they say is in the language of the system.
func Launchers(dir string) error {
	none := words.New(platform.SystemLanguage(os.Getenv)).Say("shell.launch.none")
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return words.NewFault("update.save").Because(err)
	}
	for _, l := range []struct{ name, script string }{{"nxy", launcherSh}, {"nxy.cmd", launcherCmd}} {
		// sh takes no CR, whatever the checkout the binary was built from
		want := strings.ReplaceAll(strings.ReplaceAll(l.script, "\r", ""), "{none}", none)
		path := filepath.Join(bin, l.name)
		if have, err := os.ReadFile(path); err == nil && string(have) == want {
			continue
		}
		if err := platform.WriteAtomic(path, []byte(want)); err != nil {
			return words.NewFault("update.save").Because(err)
		}
		if err := os.Chmod(path, 0o755); err != nil {
			return words.NewFault("update.save").Because(err)
		}
	}
	return nil
}

// Launcher is the launcher a copy of the plugin, <user>/bin/<v>/nxy, hands the
// command to: the shell and its updates are of the installed shell, if there is
// one in <user>/shell, whichever version is higher. A build of one's own hands
// nothing over.
func Launcher(exe, command string) (string, bool) {
	verDir := filepath.Dir(exe)
	bin := filepath.Dir(verDir)
	if command != shellName && command != "update" && command != "doctor" || filepath.Base(bin) != "bin" || !isVersion(filepath.Base(verDir)) {
		return "", false
	}
	dir := filepath.Join(filepath.Dir(bin), shellName)
	name := "nxy"
	if runtime.GOOS == "windows" {
		name = "nxy.cmd"
	}
	path := filepath.Join(dir, "bin", name)
	for _, needed := range []string{filepath.Join(dir, stateName), path} {
		if _, err := os.Stat(needed); err != nil {
			return "", false
		}
	}
	return path, true
}
