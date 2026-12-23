package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// Version is the version of the file format this package writes.
const Version = 1

// ErrNewer: the file was written by a nxy with a newer format.
var ErrNewer = errors.New("session saved by a newer version of nxy")

// Header is the first line of a session file.
type Header struct {
	Version int       `json:"v"`
	ID      string    `json:"id"`
	Dir     string    `json:"dir"` // where the conversation was opened
	Engine  string    `json:"engine"`
	Created time.Time `json:"created"`
}

// Record is every other line: an event of the conversation, or a title given by
// hand.
type Record struct {
	N     int         `json:"n"` // consecutive, from 1
	At    time.Time   `json:"at"`
	Event *chat.Event `json:"event,omitempty"`
	Title *string     `json:"title,omitempty"` // an empty one removes it
}

// Line returns the header as a line of the file, newline included.
func (h Header) Line() ([]byte, error) { return encode(h) }

// Line returns the record as a line of the file, newline included.
func (r Record) Line() ([]byte, error) { return encode(r) }

// encode writes v as one line of JSON, leaving <, > and & as they are.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// ReadHeader reads the first line of a session file.
func ReadHeader(line []byte) (Header, error) {
	var h Header
	if err := json.Unmarshal(line, &h); err != nil {
		return Header{}, fmt.Errorf("session header: %w", err)
	}
	switch {
	case h.Version > Version:
		return Header{}, ErrNewer
	case h.Version < 1 || !ValidID(h.ID):
		return Header{}, errors.New("session header: no version or no valid id")
	}
	return h, nil
}

// ReadRecord reads any other line of a session file.
func ReadRecord(line []byte) (Record, error) {
	var r Record
	if err := json.Unmarshal(line, &r); err != nil {
		return Record{}, fmt.Errorf("session record: %w", err)
	}
	if r.N < 1 || (r.Title == nil && (r.Event == nil || r.Event.Type == "")) {
		return Record{}, errors.New("session record: no number or nothing in it")
	}
	return r, nil
}

const maxID = 64

// ValidID reports whether id can name a session file in Linux and in Windows.
func ValidID(id string) bool {
	if id == "" || len(id) > maxID || reserved(id) {
		return false
	}
	return strings.IndexFunc(id, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_'
	}) < 0
}

// reserved reports whether Windows keeps that file name for a device.
func reserved(name string) bool {
	n := strings.ToUpper(name)
	switch n {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(n) == 4 && (n[:3] == "COM" || n[:3] == "LPT") && n[3] >= '1' && n[3] <= '9'
}

// maxName is how much of a folder's name its project directory keeps.
const maxName = 32

// ProjectDir names the directory that holds the sessions of a folder: its name,
// readable, and a short hash of the whole path. dir is the real path, symlinks
// resolved. With windows, case and the kind of slash do not tell folders apart.
//
// The hash at the end and the lack of dots keep the result from being a name
// Windows reserves.
func ProjectDir(dir string, windows bool) string {
	if windows {
		dir = strings.ToLower(strings.ReplaceAll(dir, `\`, "/"))
	}
	dir = strings.TrimRight(dir, "/")
	name := []rune(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return r
		}
		return '-'
	}, dir[strings.LastIndex(dir, "/")+1:]))
	readable := strings.Trim(string(name[:min(len(name), maxName)]), "-")
	if readable == "" {
		readable = "proyecto"
	}
	sum := sha256.Sum256([]byte(dir))
	return readable + "-" + hex.EncodeToString(sum[:6])
}
