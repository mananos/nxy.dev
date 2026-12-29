package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/setup"
	"github.com/mananos/nxy.dev/v2/internal/tools"
)

// optionalProgram is one that nxy shell works without and uses if it is there.
type optionalProgram struct {
	look func() (version string, found bool)
	tool string // as `nxy setup` knows it
	page string // where to get it without a package manager that is known
}

// indexCommand makes the index of codegraph of a project.
const indexCommand = "codegraph init"

// lookRtk, lookRg and lookCodegraph give the version of each program, and whether
// it is there; the tests swap them.
var (
	lookRtk = func() (string, bool) {
		_, v, ok := tools.FindRtk(os.Getenv)
		return toolVersion.FindString(v), ok
	}
	lookRg = func() (string, bool) {
		bin, ok := tools.FindRg(os.Getenv)
		if !ok {
			return "", false
		}
		ctx, cancel := context.WithTimeout(context.Background(), toolWithin)
		defer cancel()
		out, _ := exec.CommandContext(ctx, bin, "--version").Output()
		return toolVersion.FindString(string(out)), true
	}
	lookCodegraph = func() (string, bool) {
		_, v, ok := tools.FindCodegraph(os.Getenv)
		return toolVersion.FindString(v), ok
	}
)

var (
	rtkProgram       = optionalProgram{func() (string, bool) { return lookRtk() }, "rtk", "https://github.com/rtk-ai/rtk"}
	rgProgram        = optionalProgram{func() (string, bool) { return lookRg() }, "rg", "https://github.com/BurntSushi/ripgrep"}
	codegraphProgram = optionalProgram{func() (string, bool) { return lookCodegraph() }, "codegraph", "https://github.com/colbymchenry/codegraph"}
)

// addCommand is what installs p here, or where to get it.
func addCommand(p optionalProgram) string {
	goos := jsPlatform(runtime.GOOS)
	plan := setup.InstallPlan(p.tool, setup.Opts{Platform: goos, PM: setup.PackageManager(goos, tools.HasBin)})
	if len(plan.Steps) == 0 {
		return p.page
	}
	// it is typed by a person, who can be asked for the password
	return strings.Replace(plan.Steps[0].Display, "sudo -n ", "sudo ", 1)
}
