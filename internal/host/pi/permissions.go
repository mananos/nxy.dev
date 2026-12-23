package pi

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// extensionSource is the extension of Pi that asks before a tool runs.
//
//go:embed extension/nxy.ts
var extensionSource []byte

const (
	permissionsCommand = "nxy-permisos" // the extension registers it
	permissionsTitle   = "nxy:permiso"  // of the input that asks for permission
)

// ErrNoPermissions is why a Session takes no message when Pi did not load the
// extension of permissions: without it every tool would run without asking.
var ErrNoPermissions = errors.New("no cargó la extensión de permisos de nxy")

// writeExtension leaves the extension in the folder of nxy and returns its path.
// The folder is named after the content, so two versions of nxy do not share a
// file.
func writeExtension(source []byte) (string, error) {
	home, err := platform.UserDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(source)
	path, err := filepath.Abs(filepath.Join(home, "pi", fmt.Sprintf("%x", sum[:6]), "nxy.ts"))
	if err != nil {
		return "", err
	}
	written := func() bool {
		old, err := os.ReadFile(path)
		return err == nil && bytes.Equal(old, source)
	}
	if written() {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	// whole or not at all: another shell may be loading it right now
	temp, err := os.CreateTemp(filepath.Dir(path), "nxy-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name()) // nothing to remove once renamed
	_, err = temp.Write(source)
	if err := errors.Join(err, temp.Close()); err != nil {
		return "", err
	}
	if err := os.Rename(temp.Name(), path); err != nil && !written() {
		return "", err
	}
	return path, nil
}

// piCommand is what is read of a command as get_commands describes it.
type piCommand struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

func guarded(commands []piCommand) bool {
	return slices.Contains(commands, piCommand{Name: permissionsCommand, Source: "extension"})
}

// unguarded gives up on a process that runs without the extension: nothing was
// sent to it yet, and nothing will.
func (s *Session) unguarded(why string) {
	err := noPermissions(why)
	s.emit(chat.Event{Type: chat.Notice, Level: "error", Text: err.Error(), Trouble: chat.TroubleOther})
	s.destroy()
	s.drop(chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: err.Error(), Trouble: chat.TroubleOther}, err)
}

func noPermissions(why string) error {
	return &chat.Problem{Trouble: chat.TroubleOther, Err: fmt.Errorf("%w: %s", ErrNoPermissions, why)}
}

// permissionRequest is what the extension puts in the placeholder of its input.
type permissionRequest struct {
	ID    string          `json:"id"` // of the tool call
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
}

// verdict is what the extension gets back.
type verdict struct {
	Allow  bool   `json:"allow"`
	Reason string `json:"reason,omitempty"`
}

// permission answers what the person already allowed and asks them the rest.
func (s *Session) permission(r uiRequest) {
	var p permissionRequest
	// one that cannot be read is asked about, and is never already allowed
	read := json.Unmarshal([]byte(r.Placeholder), &p) == nil && p.Tool != ""
	// not during a stop: the question is cancelled and the tool does not run
	if read && s.stopping == nil && s.grants.allows(p.Tool, p.Input) {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Value: encodeVerdict(verdict{Allow: true})})
		return
	}
	q := &question{id: r.ID, kind: chat.AskPermission, tool: p.Tool, input: p.Input}
	message := string(p.Input)
	if command, ok := commandOf(p.Tool, p.Input); ok {
		message = command
	}
	s.open(q, chat.Ask{Kind: q.kind, Tool: p.ID, Title: p.Tool, Message: message})
}

func encodeVerdict(v verdict) *string {
	b, _ := json.Marshal(v) // a boolean and a string: it cannot fail
	out := string(b)
	return &out
}
