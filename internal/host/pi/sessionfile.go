package pi

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// maxSessionHeader is the most read looking for the header of a session file.
const maxSessionHeader = 64 << 10

// RemoveSessionFile deletes the file Pi keeps of a conversation of the folder
// dir. One that is already gone is no error. kept: what is at path is not such a
// file, a plain .jsonl that starts as one of that folder, and it was not touched.
func RemoveSessionFile(path, dir string) (kept bool, err error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case !filepath.IsAbs(path) || filepath.Ext(path) != ".jsonl" || !info.Mode().IsRegular():
		return true, nil
	}
	ours, err := sessionOf(path, dir)
	if err != nil || !ours {
		return err == nil, err
	}
	if err = os.Remove(path); errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return false, err
}

// sessionOf reports whether the file at path starts with the header of a session
// of Pi of the folder dir.
func sessionOf(path, dir string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxSessionHeader)).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	var header struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Cwd  string `json:"cwd"`
	}
	ours := json.Unmarshal(line, &header) == nil && header.Type == "session" && header.ID != "" &&
		header.Cwd != "" && platform.SamePath(header.Cwd, dir)
	return ours, nil
}
