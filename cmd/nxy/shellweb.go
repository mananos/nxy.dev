package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// webFile keeps the yes to each searcher of the web, in shell/web.json of the
// folder of nxy. It is read every time: other shells write it too.
type webFile struct {
	path string
	err  error // why there is no folder of nxy
}

type webSaved struct {
	Searchers []string `json:"searchers"`
}

func webAnswers() webFile {
	user, err := platform.UserDir()
	return webFile{path: filepath.Join(user, "shell", "web.json"), err: err}
}

// read is what is saved; a file that cannot be read has no yes.
func (f webFile) read() webSaved {
	var out webSaved
	if f.err != nil {
		return out
	}
	if data, err := os.ReadFile(f.path); err == nil && json.Unmarshal(data, &out) != nil {
		return webSaved{}
	}
	return out
}

// Allowed says whether the person said yes to that searcher for good.
func (f webFile) Allowed(name string) bool { return slices.Contains(f.read().Searchers, name) }

// Allow keeps a yes to those searchers, without losing what other shells save.
func (f webFile) Allow(names ...string) error {
	if f.err != nil {
		return f.err
	}
	unlock, err := lockToSave(f.path)
	if err != nil {
		return err
	}
	defer unlock()
	saved := f.read()
	saved.Searchers = append(saved.Searchers, names...)
	slices.Sort(saved.Searchers)
	saved.Searchers = slices.Compact(saved.Searchers)
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(f.path, append(data, '\n'))
}
