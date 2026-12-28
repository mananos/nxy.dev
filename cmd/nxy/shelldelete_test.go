package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/store/sessions"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestDeleteSession(t *testing.T) {
	dir := t.TempDir()
	store := sessions.New(t.TempDir(), words.New("es"))
	held := &shellSessions{store: store, dir: dir, id: "aqui"}
	line, err := json.Marshal(map[string]any{"type": "session", "version": 3, "id": "0199aaaa", "cwd": dir})
	if err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(t.TempDir(), "pi.jsonl")
	mustWrite(t, engine, string(line)+"\n")
	saved := func(id, file string) *sessions.Log {
		l, err := store.Create(session.Header{ID: id, Dir: dir, Engine: "pi"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		if _, err := l.Append(chat.Event{Type: chat.Session, Session: file}); err != nil {
			t.Fatal(err)
		}
		return l
	}
	saved("aqui", engine).Close()
	busy := saved("otra", engine)

	refused := func(id, key string) {
		t.Helper()
		if _, err := held.Delete(id); !errors.Is(err, words.NewFault(key)) {
			t.Fatalf("Delete(%s) = %v, want %s", id, err, key)
		}
		if _, err := os.Stat(engine); err != nil {
			t.Fatalf("the file of Pi is gone: %v", err)
		}
	}
	refused("aqui", "sessions.delete_open")
	refused("otra", "sessions.delete_busy")
	busy.Close()
	if warning, err := held.Delete("otra"); warning != nil || err != nil {
		t.Fatalf("Delete = %v, %v", warning, err)
	}
	if _, err := os.Stat(engine); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file of Pi stays: %v", err)
	}
	if _, err := store.Read(dir, "otra"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the session stays: %v", err)
	}

	foreign := filepath.Join(t.TempDir(), "notes.jsonl")
	mustWrite(t, foreign, "mine\n")
	saved("ajena", foreign).Close()
	if warning, err := held.Delete("ajena"); err != nil || !errors.Is(warning, words.NewFault("sessions.engine_kept")) {
		t.Fatalf("Delete of a foreign file = %v, %v", warning, err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("it was touched: %v", err)
	}
}
