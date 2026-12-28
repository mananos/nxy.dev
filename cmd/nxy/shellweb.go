package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// webFile keeps the yes to search the web, in shell/web.json of the folder of
// nxy. It is read every time: other shells write it too.
type webFile struct {
	path string
	err  error // why there is no folder of nxy
}

type webSaved struct {
	// Searchers are those of the yes of before, one for each: they do not count
	// and stay in the file.
	Searchers []string `json:"searchers,omitempty"`
	Allowed   bool     `json:"allowed"`
	// Offered is that installing the search was offered already.
	Offered bool `json:"offered,omitempty"`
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

// Allowed says whether the person said yes to the web for good.
func (f webFile) Allowed() bool { return f.read().Allowed }

// Offered says whether installing the search of the web was offered already.
func (f webFile) Offered() bool { return f.read().Offered }

// MarkOffered keeps that it was offered: it is not offered nor warned again.
func (f webFile) MarkOffered() error { return f.save("offered", true) }

// savedSearcher is the searcher the person chose for the chats of dir; a repo
// does not choose it.
func savedSearcher(dir string) string {
	shell, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
	searcher, _ := shell["searcher"].(string)
	return searcher
}

// Allow keeps the yes, without losing what other shells save.
func (f webFile) Allow() error { return f.save("allowed", true) }

// Withdraw takes the yes back: the next search asks again.
func (f webFile) Withdraw() error { return f.save("allowed", false) }

// save keeps value in key and leaves the rest of the file as it is.
func (f webFile) save(key string, value bool) error {
	if f.err != nil {
		return f.err
	}
	unlock, err := lockToSave(f.path)
	if err != nil {
		return err
	}
	defer unlock()
	saved := map[string]any{}
	// a file that cannot be read has nothing to keep
	if data, err := os.ReadFile(f.path); err == nil && (json.Unmarshal(data, &saved) != nil || saved == nil) {
		saved = map[string]any{}
	}
	saved[key] = value
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(f.path, append(data, '\n'))
}
