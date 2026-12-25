// Package kit installs, in a folder of nxy alone, the programs the shell needs:
// Node and packages of npm. A version is a folder, <program>/<version>, that is
// there only once it is whole: it is made apart and renamed.
package kit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	lockName   = "lock"
	tmpPrefix  = "tmp-"
	runTimeout = time.Minute
)

// Kit installs into Dir. The zero values of the rest are what is used for real:
// nodejs.org, this system and the sums written here.
type Kit struct {
	Dir       string
	NodeURL   string
	OS, Arch  string
	Sums      map[string]string // by name of the archive of Node
	Transport http.RoundTripper
}

// FromEnv is the Kit of dir for this run: NXY_NODE_URL changes where Node is.
func FromEnv(dir string) Kit { return Kit{Dir: dir, NodeURL: os.Getenv("NXY_NODE_URL")} }

// Folder is where that version of a program is, or would be.
func (k Kit) Folder(program, v string) string { return filepath.Join(k.Dir, program, v) }

// lock takes the folder, which only one process changes, without waiting, and
// deletes what runs that died left.
func (k Kit) lock() (func(), error) {
	if err := os.MkdirAll(k.Dir, 0o755); err != nil {
		return nil, saving(err)
	}
	lock, err := platform.TryLock(filepath.Join(k.Dir, lockName))
	if errors.Is(err, platform.ErrLocked) {
		return nil, words.NewFault("kit.busy")
	}
	if err != nil {
		return nil, saving(err)
	}
	entries, _ := os.ReadDir(k.Dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			remove(filepath.Join(k.Dir, e.Name()))
		}
	}
	return func() { _ = lock.Unlock() }, nil
}

// temp is a new folder to work in, and what deletes it.
func (k Kit) temp() (string, func(), error) {
	dir, err := os.MkdirTemp(k.Dir, tmpPrefix+"*")
	if err != nil {
		return "", nil, saving(err)
	}
	return dir, func() { remove(dir) }, nil
}

// place renames the folder made to <program>/<v>, moving aside into tmp one
// that was there and did not work.
func (k Kit) place(made, tmp, program, v string) (err error) {
	final := k.Folder(program, v)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return saving(err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(filepath.Dir(final)) // only if nothing is left in it
		}
	}()
	if _, err := os.Stat(final); err == nil {
		if err := rename(final, filepath.Join(tmp, "old")); err != nil {
			return saving(err)
		}
	}
	if err := rename(made, final); err != nil {
		return saving(err)
	}
	return nil
}

// prune deletes the versions of program older than v. Each is moved aside first:
// one that cannot be moved stays whole.
func (k Kit) prune(program, v string) {
	entries, _ := os.ReadDir(filepath.Join(k.Dir, program))
	for _, e := range entries {
		old := e.Name()
		if !e.IsDir() || version.Compare(old, "0.0.0-beta.0") < 0 || version.Compare(old, v) >= 0 {
			continue
		}
		aside := filepath.Join(k.Dir, tmpPrefix+program+"-"+old)
		if os.Rename(k.Folder(program, old), aside) == nil {
			remove(aside)
		}
	}
}

// Package is a package of npm to be installed.
type Package struct {
	Program string // its folder in the Kit
	Name    string // in the registry
	Version string // exact
	Entry   string // a file of the package that must be there
	Starts  bool   // Entry is run with node, asked for its version
	Again   bool   // install it also if it is whole, to repair it
}

// Install leaves p in its folder and returns it, installing Node first if it is
// missing. What is already whole is kept as it is; a failure or a cancel leaves
// nothing half done.
func (k Kit) Install(ctx context.Context, p Package) (folder string, err error) {
	defer func() { err = cancelled(ctx, err) }()
	unlock, err := k.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	node, err := k.node(ctx)
	if err != nil {
		return "", err
	}
	final := k.Folder(p.Program, p.Version)
	if p.Again || whole(ctx, node, final, p) != nil {
		tmp, done, err := k.temp()
		if err != nil {
			return "", err
		}
		defer done()
		prefix := filepath.Join(tmp, "prefix")
		if err := npmInstall(ctx, node, tmp, prefix, p); err != nil {
			return "", err
		}
		if err := whole(ctx, node, prefix, p); err != nil {
			return "", err
		}
		if err := k.place(prefix, tmp, p.Program, p.Version); err != nil {
			return "", err
		}
	}
	k.prune(p.Program, p.Version)
	return final, nil
}

// whole checks that the package is in prefix, in its version, and starts.
func whole(ctx context.Context, node Node, prefix string, p Package) error {
	dir := filepath.Join(prefix, "node_modules", filepath.FromSlash(p.Name))
	var found struct {
		Version string `json:"version"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err == nil {
		err = json.Unmarshal(data, &found)
	}
	if err == nil && found.Version != p.Version {
		err = fmt.Errorf("%s@%s", p.Name, found.Version)
	}
	entry := filepath.Join(dir, filepath.FromSlash(p.Entry))
	if err == nil {
		_, err = os.Stat(entry)
	}
	if err == nil && p.Starts {
		_, err = run(ctx, prefix, node.Exe, entry, "--version")
	}
	if err != nil {
		return words.NewFault("kit.run").Because(err)
	}
	return nil
}

// run runs a program that has to answer soon, and returns what it wrote.
func run(ctx context.Context, dir string, argv ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	res, err := platform.RunTree(ctx, platform.TreeSpec{Dir: dir, Argv: argv, Keep: 4096})
	if err == nil && res.Exit != 0 {
		err = fmt.Errorf("exit %d %s", res.Exit, strings.TrimSpace(res.Stderr))
	}
	return strings.TrimSpace(res.Stdout), err
}

// cancelled is err, unless it comes from ctx having ended.
func cancelled(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// saving is a failure to write in the folder of nxy, because of err.
func saving(err error) error { return words.NewFault("kit.save").Because(err) }

// system is the one whose programs are installed.
func (k Kit) system() string {
	if k.OS != "" {
		return k.OS
	}
	return runtime.GOOS
}

// Windows holds for a moment the files of a program that just ran, or that an
// antivirus is reading: rename and remove try for a while.
const (
	tries = 30
	pause = 100 * time.Millisecond
)

func rename(from, to string) (err error) {
	for range tries {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(pause)
	}
	return err
}

// remove deletes what it can; what stays is deleted by a later run.
func remove(path string) {
	for range tries {
		if os.RemoveAll(path) == nil {
			return
		}
		time.Sleep(pause)
	}
}
