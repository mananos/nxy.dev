package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shellOwner is what this copy of nxy does because of where it is installed,
// before anything is opened. It reports whether the command is done.
func shellOwner(args []string, stderr io.Writer) (int, bool) {
	exe, err := os.Executable()
	if err != nil {
		return 0, false
	}
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	if _, ok := update.At(exe); ok {
		return shellCopy(command, stderr)
	}
	launcher, ok := update.Launcher(exe, command)
	if !ok {
		return 0, false
	}
	code, _, err := platform.RunScript(context.Background(), launcher, args)
	return code, err == nil // if it cannot start, this binary answers
}

// shellCopy is the copy of the installed shell: it runs its own commands, and
// never one of the plugin, so it never opens the database.
func shellCopy(command string, stderr io.Writer) (int, bool) {
	said := func() *words.Words {
		dir, _ := os.Getwd()
		return words.New(shellLang("", dir, func() string { return platform.SystemLanguage(os.Getenv) }))
	}
	if update.Owns(command) {
		if os.Getenv(update.FailedEnv) != "" {
			fmt.Fprintln(stderr, launchWarning(said()))
		}
		return 0, false
	}
	if _, ofPlugin := commands[command]; ofPlugin {
		fmt.Fprintln(stderr, said().Say("shell.plugin.command", "command", command))
	} else {
		fmt.Fprintln(stderr, said().Say("shell.plugin.commands"))
	}
	return 1, true
}

// launchWarning says that the version in use did not start, when the launcher
// told so; else it is empty.
func launchWarning(said *words.Words) string {
	failed := os.Getenv(update.FailedEnv)
	if failed == "" {
		return ""
	}
	return said.Say("shell.launch.failed", "version", failed, "running", version.Version)
}
