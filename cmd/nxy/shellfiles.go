package main

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shellFilesMost are the files looked at in a folder, however big it is.
const shellFilesMost = 20000

// shellFiles are the files of dir that an @ offers, by their path from it: those
// git does not ignore or, without git, those of the folder. Never one with keys.
func shellFiles(ctx context.Context, dir string) []string {
	files, err := platform.GitFiles(ctx, dir)
	if err != nil {
		files = walkFiles(ctx, dir)
	}
	files = files[:min(len(files), shellFilesMost)]
	return slices.DeleteFunc(files, func(name string) bool {
		if ctx.Err() != nil {
			return true // nobody waits for them
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		// git also lists what was deleted, and the folders of other repos
		info, err := os.Stat(path)
		return err != nil || info.IsDir() || pi.HoldsKeys(path)
	})
}

// shellImageMost is the biggest file that is read to be added as an image.
const shellImageMost = 64 << 20

// shellProject are the files of the folder of the shell.
type shellProject struct{ dir string }

func (p shellProject) List(ctx context.Context) []string { return shellFiles(ctx, p.dir) }

// Read gives what a file offered holds. The list is of a while ago, and a path
// may lead anywhere: it is seen again that it is in the folder, by where it
// really is, that it has no keys, that it is a plain file and not too big.
func (p shellProject) Read(name string) ([]byte, error) {
	root, err := os.OpenRoot(p.dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	name = filepath.FromSlash(name)
	// a root follows no link or junction that leads out of it
	info, err := root.Stat(name)
	switch {
	case err != nil || !info.Mode().IsRegular():
		return nil, words.NewFault("shell.image.outside")
	case pi.HoldsKeys(filepath.Join(p.dir, name)):
		return nil, words.NewFault("shell.image.keys")
	case info.Size() > shellImageMost:
		return nil, words.NewFault("shell.image.too_heavy", "max", shellImageMost>>20)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	// it may have grown meanwhile
	return io.ReadAll(io.LimitReader(f, shellImageMost))
}

// ReadPath gives what a file named by hand holds, from anywhere: a full path, or
// one from the home of the person, of a plain file with no keys and not too big.
// One of the network or of a device is not even looked at.
func (p shellProject) ReadPath(path string) ([]byte, error) {
	if len(path) > 1 && path[0] == '~' && os.IsPathSeparator(path[1]) {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, path[2:])
	}
	network := strings.HasPrefix(path, `\\`) || runtime.GOOS == "windows" && strings.HasPrefix(path, "//")
	if network || !filepath.IsAbs(path) {
		return nil, words.NewFault("shell.image.outside")
	}
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular():
		return nil, words.NewFault("shell.image.outside")
	case pi.HoldsKeys(path):
		return nil, words.NewFault("shell.image.keys")
	case info.Size() > shellImageMost:
		return nil, words.NewFault("shell.image.too_heavy", "max", shellImageMost>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	// it may have grown meanwhile
	return io.ReadAll(io.LimitReader(f, shellImageMost))
}

// walkFiles are the files under dir, without node_modules or hidden folders.
func walkFiles(ctx context.Context, dir string) (files []string) {
	// what cannot be listed is left out, so there is no error to tell
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil || len(files) >= shellFilesMost:
			return fs.SkipAll
		case err != nil:
			return nil
		case d.IsDir():
			if path != dir && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if rel, err := filepath.Rel(dir, path); err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	return files
}
