// Package shell is the conversation in the terminal: it reads keys, follows
// what is said and draws it. It knows neither the engine, nor the disk, nor the
// console: they come through the interfaces of this file.
package shell

import (
	"context"
	"io"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

// Screen is the terminal, already in raw mode.
type Screen interface {
	io.Writer
	// Input gives what is typed. It is closed when the terminal is gone.
	Input() <-chan []byte
	// Size is the size of the visible window.
	Size() (cols, rows int, err error)
}

// Chat is the conversation going on, which is saved as a session.
type Chat interface {
	// Snapshot is the conversation as saved, and the number of the last record
	// in it, to Follow from.
	Snapshot() (chat.Chat, int)
	// Follow gives the records saved after from. It is closed once there will be
	// no more, or when ctx is cancelled.
	Follow(ctx context.Context, from int) <-chan session.Record
	// Send gives the engine a message. It may take long.
	Send(text string) error
	// Answer replies to an open question. It may take long.
	Answer(id string, a chat.Answer) error
	// Stop ends the running turn and returns what was waiting in the queue. It
	// may take long.
	Stop() chat.Pending
}
