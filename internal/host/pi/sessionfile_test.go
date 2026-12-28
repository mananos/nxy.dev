package pi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveSessionFile(t *testing.T) {
	dir, held := t.TempDir(), t.TempDir()
	header := func(kind, cwd string) string {
		line, err := json.Marshal(map[string]any{"type": kind, "version": 3, "id": "0199aaaa", "cwd": cwd})
		if err != nil {
			t.Fatal(err)
		}
		return string(line) + "\n{\"type\":\"message\"}\n"
	}
	write := func(name, text string) string {
		path := filepath.Join(held, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	stays := func(path string) {
		t.Helper()
		kept, err := RemoveSessionFile(path, dir)
		if err != nil || !kept {
			t.Errorf("%s: kept %v, %v", path, kept, err)
		}
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s is gone: %v", path, err)
		}
	}

	ours := write("ours.jsonl", header("session", dir))
	other := write("other.jsonl", header("session", dir))
	if kept, err := RemoveSessionFile(ours, dir); kept || err != nil {
		t.Fatalf("ours: kept %v, %v", kept, err)
	}
	if _, err := os.Stat(ours); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("another one is gone: %v", err)
	}
	// already gone is not an error
	if kept, err := RemoveSessionFile(ours, dir); kept || err != nil {
		t.Fatalf("gone: kept %v, %v", kept, err)
	}

	stays(write("notes.txt", header("session", dir)))
	stays(write("elsewhere.jsonl", header("session", t.TempDir())))
	stays(write("nowhere.jsonl", header("session", "")))
	stays(write("message.jsonl", header("message", dir)))
	stays(write("broken.jsonl", "not json\n"))
	stays(write("empty.jsonl", ""))
	folder := filepath.Join(held, "folder.jsonl")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	stays(folder)

	link := filepath.Join(held, "link.jsonl")
	if err := os.Symlink(other, link); err != nil {
		t.Logf("no links here: %v", err)
		return
	}
	stays(link)
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("what it points at is gone: %v", err)
	}
}
