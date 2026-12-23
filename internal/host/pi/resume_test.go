package pi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// TestPiResume checks that the installed Pi goes on with a session file: it
// reports that file and keeps its messages. It calls no model and needs no
// account, and only runs on request: NXY_PI_TREE=1.
func TestPiResume(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	dir, agent := t.TempDir(), t.TempDir()
	env := []string{"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"}
	file := seedSession(t, dir)

	t.Run("informa el archivo", func(t *testing.T) {
		s, err := Open(Options{Dir: dir, Session: file, Env: env})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-s.Events():
				if !ok {
					t.Fatal("events closed without the session")
				}
				if e.Type != chat.Session {
					continue
				}
				if e.Session != file {
					t.Errorf("session = %q, want %q", e.Session, file)
				}
				return
			case <-timeout:
				t.Fatal("Pi did not report its session")
			}
		}
	})

	t.Run("conserva los mensajes", func(t *testing.T) {
		got := piMessages(t, install, dir, file, env)
		want := []string{"user: la clave es ZAFIRO", "assistant: anotada"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("messages = %q, want %q", got, want)
		}
	})
}

// seedSession writes a session of version 3 with a message and its answer, as
// Pi would have left it for the folder dir.
func seedSession(t *testing.T, dir string) string {
	t.Helper()
	const at = "2026-01-02T03:04:05.000Z"
	text := func(s string) []map[string]any { return []map[string]any{{"type": "text", "text": s}} }
	entries := []map[string]any{
		{"type": "session", "version": 3, "id": "0199aaaa-bbbb-7ccc-8ddd-eeeeffff0000", "timestamp": at, "cwd": dir},
		{"type": "message", "id": "a1b2c3d4", "parentId": nil, "timestamp": at, "message": map[string]any{
			"role": "user", "content": text("la clave es ZAFIRO"), "timestamp": 1767323045000,
		}},
		{"type": "message", "id": "b2c3d4e5", "parentId": "a1b2c3d4", "timestamp": at, "message": map[string]any{
			"role": "assistant", "content": text("anotada"), "timestamp": 1767323046000,
			"api": "anthropic-messages", "provider": "anthropic", "model": "claude-sonnet-4-5", "stopReason": "stop",
			"usage": map[string]any{
				"input": 1, "output": 1, "cacheRead": 0, "cacheWrite": 0, "totalTokens": 2,
				"cost": map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0},
			},
		}},
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "sembrada.jsonl")
	if err := os.WriteFile(file, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// piMessages launches Pi on the session file and returns what get_messages says
// of the conversation, each message as "role: text".
func piMessages(t *testing.T, install Install, dir, file string, env []string) []string {
	t.Helper()
	tree, err := platform.StartTree(platform.TreeSpec{
		Dir:  dir,
		Argv: append(install.Argv(), "--mode", "rpc", "--session", file),
		Env:  env,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // runs before the folders are removed
		tree.Kill()
		select {
		case <-tree.Done:
		case <-time.After(treeWait):
			t.Error("the tree did not end")
		}
	})
	if _, err := tree.Stdin.Write([]byte(`{"id":"1","type":"get_messages"}` + "\n")); err != nil {
		t.Fatal(err)
	}

	answer := make(chan []byte, 1)
	go func() { // reads to the end: Pi must never wait for its reader
		defer close(answer)
		told := false
		_ = readLines(tree.Stdout, func(record []byte) {
			var r struct{ Type, ID string }
			if !told && json.Unmarshal(record, &r) == nil && r.Type == "response" && r.ID == "1" {
				told = true
				answer <- bytes.Clone(record)
			}
		}, func() {})
	}()

	var record []byte
	select {
	case record = <-answer:
	case <-time.After(treeWait):
		t.Fatalf("no answer to get_messages; stderr %s", tree.Stderr())
	}
	var r struct {
		Success bool
		Data    struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(record, &r); err != nil || !r.Success {
		t.Fatalf("get_messages: %v, record %q, stderr %s", err, record, tree.Stderr())
	}
	var out []string
	for _, m := range r.Data.Messages {
		if m.Role == "system" { // the prompt of Pi, not of the conversation
			continue
		}
		var blocks []struct{ Text string }
		if err := json.Unmarshal(m.Content, &blocks); err != nil {
			t.Fatalf("content %s: %v", m.Content, err)
		}
		var text strings.Builder
		for _, b := range blocks {
			text.WriteString(b.Text)
		}
		out = append(out, m.Role+": "+text.String())
	}
	return out
}
