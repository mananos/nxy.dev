package update

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Program is what installs itself as the shell: the file at Path, of Version, in
// Channel. AddPath puts the launchers in the PATH, or takes them out; nil leaves
// the PATH alone.
type Program struct {
	Path, Version, Channel string
	AddPath                func(remove bool) error
}

// LauncherDir is the folder of the launchers of the shell in dir.
func LauncherDir(dir string) string { return filepath.Join(dir, "bin") }

// Setup installs p in the shell of dir, or repairs it: its copy, the launchers,
// the PATH and at last the state. Whatever fails undoes what was added and
// leaves what was installed as it was.
func Setup(dir string, p Program) (state State, err error) {
	if !isVersion(p.Version) {
		return State{}, words.NewFault("update.save").Because(errors.New(p.Version))
	}
	_, statErr := os.Stat(dir)
	fresh := errors.Is(statErr, fs.ErrNotExist)
	unlock, err := lockShell(dir)
	if err != nil {
		return State{}, err
	}
	var undo []func()
	defer func() {
		if err != nil {
			for i := len(undo) - 1; i >= 0; i-- {
				undo[i]()
			}
		}
		unlock()
		if err != nil && fresh {
			_ = os.Remove(filepath.Join(dir, lockName))
			_ = os.Remove(dir) // only if nothing is left in it
		}
	}()
	removeDead(dir)
	old, err := ReadState(dir)
	if err != nil {
		return State{}, err
	}
	backup, err := p.copyInto(dir, &undo)
	if err != nil {
		return old, err
	}
	undo = append(undo, restoreLaunchers(dir))
	if err = Launchers(dir); err != nil {
		return old, err
	}
	if p.AddPath != nil {
		// before calling it: it may fail half done. An installed shell keeps its entry.
		if old.Current == "" {
			undo = append(undo, func() { _ = p.AddPath(true) })
		}
		if err = p.AddPath(false); err != nil {
			return old, err
		}
	}
	next := old.with(p.Channel, p.Version, starts(context.Background(), dir))
	if err = next.write(dir); err != nil {
		return old, err
	}
	if backup != "" {
		_ = os.Remove(backup) // one that is running may stay until the next time
	}
	prune(dir, next)
	return next, nil
}

// copyInto leaves the program in the folder of its version, adding to undo how
// to take it back. backup is where a different one that was there went.
func (p Program) copyInto(dir string, undo *[]func()) (backup string, err error) {
	name := exeName(runtime.GOOS)
	folder := filepath.Join(dir, p.Version)
	path := filepath.Join(folder, name)
	want := sumOf(p.Path)
	if want != "" && sumOf(path) == want {
		if err := os.Chmod(path, 0o755); err != nil {
			return "", words.NewFault("update.save").Because(err)
		}
		return "", nil
	}
	from, err := os.Open(p.Path)
	if err != nil {
		return "", words.NewFault("update.save").Because(err)
	}
	defer from.Close()
	if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		*undo = append(*undo, func() { _ = os.Remove(folder) })
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", words.NewFault("update.save").Because(err)
	}
	tmp, err := os.CreateTemp(folder, "*.tmp"+filepath.Ext(name))
	if err != nil {
		return "", words.NewFault("update.save").Because(err)
	}
	defer os.Remove(tmp.Name()) // gone already once renamed
	_, err = io.Copy(tmp, from)
	if closed := tmp.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err != nil {
		return "", words.NewFault("update.save").Because(err)
	}
	// moved aside and not written over: Windows lets a running one be renamed
	if _, err := os.Lstat(path); err == nil {
		backup = path + ".old.tmp" + filepath.Ext(name)
		if err := os.Rename(path, backup); err != nil {
			return "", words.NewFault("update.save").Because(err)
		}
		*undo = append(*undo, func() { _ = os.Rename(backup, path) })
	} else {
		*undo = append(*undo, func() { _ = os.Remove(path) })
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", words.NewFault("update.save").Because(err)
	}
	return backup, nil
}

// restoreLaunchers remembers the launchers of dir as they are, and returns what
// puts them back.
func restoreLaunchers(dir string) func() {
	bin := LauncherDir(dir)
	_, err := os.Stat(bin)
	made := errors.Is(err, fs.ErrNotExist)
	var back []func()
	for _, name := range []string{"nxy", "nxy.cmd"} {
		path := filepath.Join(bin, name)
		was, err := os.ReadFile(path)
		switch {
		case err == nil:
			back = append(back, func() {
				if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, was) {
					_ = platform.WriteAtomic(path, was)
					_ = os.Chmod(path, 0o755)
				}
			})
		case errors.Is(err, fs.ErrNotExist):
			back = append(back, func() { _ = os.Remove(path) })
		}
	}
	return func() {
		for _, f := range back {
			f()
		}
		if made {
			_ = os.Remove(bin)
		}
	}
}
