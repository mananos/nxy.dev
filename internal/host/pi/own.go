package pi

import (
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// What nxy installs when the person has none that serves.
const (
	// TestedVersion is the Pi the shell was tried with, and the one installed.
	TestedVersion = "1.11.0"
	// Package is the one of Pi in the registry of npm.
	Package = "@earendil-works/pi-coding-agent"
	// Entry is the file of Package that runs it.
	Entry = "dist/bundle/cli.js"
)

// ToolsDir is where the copies of nxy are, one folder for each
// <program>/<version>.
func ToolsDir() (string, error) {
	home, err := platform.UserDir()
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(home, "shell", "tools"))
}

var fullVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// highest is the highest version of program among the copies of nxy that whole
// takes, and the file whole says it is run by; empty if there is none.
func highest(program string, whole func(folder, v string) (string, bool)) (v, file string) {
	tools, err := ToolsDir()
	if err != nil {
		return "", ""
	}
	entries, _ := os.ReadDir(filepath.Join(tools, program))
	for _, e := range entries {
		name := e.Name()
		if !fullVersion.MatchString(name) || v != "" && version.Compare(name, v) <= 0 {
			continue
		}
		if f, ok := whole(filepath.Join(tools, program, name), name); ok {
			v, file = name, f
		}
	}
	return v, file
}

// ownPi is the Pi of nxy, with the node it asks for.
func ownPi() (cli, v, engines string) {
	asked := map[string]string{}
	v, cli = highest("pi", func(folder, v string) (string, bool) {
		cli := cliIn(folder)
		if _, err := os.Stat(cli); err != nil || version.Compare(v, MinVersion) < 0 {
			return "", false
		}
		found, node, err := packageVersion(cli)
		asked[v] = node
		return cli, err == nil && found == v
	})
	return cli, v, asked[v]
}

// ownNode is the Node of nxy that is new enough for engines. Its version is
// that of its folder, so it is not run.
func ownNode(engines string) (exe, v string) {
	min := minNode(engines)
	v, exe = highest("node", func(folder, v string) (string, bool) {
		exe := filepath.Join(folder, "bin", "node")
		if runtime.GOOS == "windows" {
			exe = filepath.Join(folder, "node.exe")
		}
		info, err := os.Stat(exe)
		return exe, err == nil && info.Mode().IsRegular() && (min == "" || version.Compare(v, min) >= 0)
	})
	return exe, v
}

// cliIn is where the cli.js of the Pi installed in folder is.
func cliIn(folder string) string {
	return filepath.Join(folder, "node_modules", filepath.FromSlash(Package), "dist", "bundle", "cli.js")
}

// agentDir is the folder of the Pi of the person, whose environment adds env to
// the one of nxy; empty if there is no way to know it.
func agentDir(env []string) string {
	dir := os.Getenv("PI_CODING_AGENT_DIR")
	for _, v := range env {
		if value, ok := strings.CutPrefix(v, "PI_CODING_AGENT_DIR="); ok {
			dir = value
		}
	}
	home, err := os.UserHomeDir()
	switch {
	case dir == "" && err == nil:
		return filepath.Join(home, ".pi", "agent")
	case (dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`)) && err == nil:
		return filepath.Join(home, dir[1:])
	}
	return dir
}

// personAddon says if the Pi of the person loads the package of a, as its
// settings.json tells, and where npm leaves it there.
func personAddon(a Addon, env []string) (modules string, ok bool) {
	dir := agentDir(env)
	if dir == "" {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return "", false
	}
	var settings struct {
		Packages   []json.RawMessage `json:"packages"`
		Extensions []json.RawMessage `json:"extensions"`
	}
	// a field of another shape leaves the other one readable
	_ = json.Unmarshal(data, &settings)
	for _, raw := range append(settings.Packages, settings.Extensions...) {
		// a source alone, or an object with it
		var source string
		if json.Unmarshal(raw, &source) != nil {
			var object struct {
				Source string `json:"source"`
			}
			_ = json.Unmarshal(raw, &object)
			source = object.Source
		}
		if isSource(source, a.Name) {
			return filepath.Join(dir, "npm", "node_modules"), true
		}
	}
	return "", false
}

// isSource says if source, of npm, of git or a path, is the package name.
func isSource(source, name string) bool {
	if spec, ok := strings.CutPrefix(source, "npm:"); ok {
		if at := strings.LastIndex(spec, "@"); at > 0 {
			spec = spec[:at]
		}
		return spec == name
	}
	base := path.Base(strings.TrimRight(strings.ReplaceAll(source, `\`, "/"), "/"))
	base, _, _ = strings.Cut(base, "@")
	return strings.TrimSuffix(base, ".git") == name
}

// ownAddon is the copy of nxy of a: its folder and the file Pi loads; empty if
// there is none that is whole.
func ownAddon(a Addon) (folder, entry string) {
	_, entry = highest(a.Program, func(dir, v string) (string, bool) {
		pkg := filepath.Join(dir, "node_modules", filepath.FromSlash(a.Name))
		data, err := os.ReadFile(filepath.Join(pkg, "package.json"))
		var found struct {
			Version string `json:"version"`
		}
		if err != nil || json.Unmarshal(data, &found) != nil || found.Version != v {
			return "", false
		}
		entry := filepath.Join(pkg, filepath.FromSlash(a.Entry))
		if _, err := os.Stat(entry); err != nil {
			return "", false
		}
		folder = dir // the versions that are whole come in growing order
		return entry, true
	})
	return folder, entry
}

// addonModules is the node_modules where the package of a is: the one of the Pi
// of the person, or else the one of the copy of nxy; empty if it is in neither.
func addonModules(a Addon) string {
	if modules, ok := personAddon(a, nil); ok {
		return modules
	}
	if folder, _ := ownAddon(a); folder != "" {
		return filepath.Join(folder, "node_modules")
	}
	return ""
}

// ownExtensions are the files of the copies of nxy that a Pi, whose environment
// adds env, has to be given: none of a package the person already has in theirs.
func ownExtensions(env []string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(providers)) {
		a := providers[name].addon
		if a == nil {
			continue
		}
		if _, theirs := personAddon(*a, env); theirs {
			continue
		}
		if _, entry := ownAddon(*a); entry != "" {
			out = append(out, entry)
		}
	}
	return out
}

// bundled is the copy the package of a brings of its program; empty if it is not
// there.
func bundled(a Addon) string {
	modules := addonModules(a)
	if modules == "" || a.binaries == nil {
		return ""
	}
	found, _ := filepath.Glob("/lib/ld-musl-*")
	// hoisted, or inside the package
	folders := []string{modules, filepath.Join(modules, filepath.FromSlash(a.Name), "node_modules")}
	for _, binary := range a.binaries(runtime.GOOS, runtime.GOARCH, len(found) > 0) {
		for _, folder := range folders {
			file := filepath.Join(folder, filepath.FromSlash(binary))
			if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
				return file
			}
		}
	}
	return ""
}

// AddonState says of the package the provider needs whether it is there to be
// used, or else whether the copy of nxy was left incomplete.
func AddonState(provider string) (installed, broken bool) {
	a, ok := AddonOf(provider)
	if !ok {
		return false, false
	}
	return stateOf(a)
}

// stateOf is AddonState of any package.
func stateOf(a Addon) (installed, broken bool) {
	if _, theirs := personAddon(a, nil); theirs {
		return true, false
	}
	folder, _ := ownAddon(a)
	if folder != "" && (a.binaries == nil || bundled(a) != "") {
		return true, false
	}
	left, _ := highest(a.Program, func(dir, _ string) (string, bool) { return dir, true })
	return false, left != ""
}
