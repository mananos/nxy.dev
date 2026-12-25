package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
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
