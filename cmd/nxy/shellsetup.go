package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/setup"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// setupShell is nxy update --setup: the installer runs it from the program it
// downloaded, which installs itself as the shell. Over an installed one it
// repairs it or changes its channel.
func setupShell(f updateFlags, stdout io.Writer, said *words.Words) error {
	user, err := platform.UserDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return words.NewFault("update.save").Because(err)
	}
	dir := filepath.Join(user, "shell")
	folder := update.LauncherDir(dir)
	program := update.Program{Path: exe, Version: version.Version, Channel: cmp.Or(f.channel, update.Stable)}
	if !f.noPath {
		program.AddPath = func(remove bool) error {
			r := runSetupPlan(setup.ShellPathPlan(setup.ShellPathOpts{
				Platform: jsPlatform(runtime.GOOS), Dir: folder, Home: homeDir(), Remove: remove,
			}))
			if r.OK {
				return nil
			}
			return words.NewFault("update.setup.path").Because(errors.New(cmp.Or(strings.TrimSpace(r.Tail), r.FailedAt)))
		}
	}
	state, err := update.Setup(dir, program)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, said.Say("update.setup.done", "version", state.Current, "channel", state.Channel, "folder", dir))
	if f.noPath {
		fmt.Fprintln(stdout, said.Say("update.setup.no_path", "folder", folder))
	} else {
		fmt.Fprintln(stdout, said.Say("update.setup.path_added", "folder", folder))
	}
	if _, missing := pi.Missing(); missing != nil {
		fmt.Fprintln(stdout, said.Say("shell.first.setup"))
	}
	// the folder of the plugin, which is only looked at
	if v, _ := update.Newest(filepath.Dir(stableShimPath(user)), runtime.GOOS); v != "" {
		fmt.Fprintln(stdout, said.Say("update.setup.plugin", "version", v))
	}
	return nil
}
