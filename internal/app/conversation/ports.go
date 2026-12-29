package conversation

import (
	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

// Engine is a conversation going on with a model.
type Engine interface {
	// Events is what happens in it. It is closed after Close.
	Events() <-chan chat.Event
	// Send gives it a message, with the images of its tags in order.
	Send(text string, images ...chat.Image) error
	// SendLater gives it a message that waits for the running turn to end.
	SendLater(text string, images ...chat.Image) error
	// Stop ends the running turn and returns what was waiting in the queue.
	Stop() chat.Pending
	// Withdraw takes out of the queue the last message with that text, of those
	// given with SendLater if later, without stopping anything; false if it was
	// used already.
	Withdraw(text string, later bool) (bool, error)
	// Answer replies to an open question.
	Answer(id string, a chat.Answer) error
	// Models lists the models the engine has configured.
	Models() ([]chat.ModelInfo, error)
	// SetModel changes the model, also in the middle of a turn.
	SetModel(provider, id string) error
	// Efforts lists the thinking levels of the model in use.
	Efforts() ([]string, error)
	// SetEffort changes the thinking level.
	SetEffort(level string) error
	// SetMode changes how much is asked about, also in the middle of a turn.
	SetMode(m chat.Mode) error
	// Commands names the commands the engine takes in a message.
	Commands() ([]chat.CommandInfo, error)
	// Providers lists the providers that can be signed in to; with the id of one
	// in refresh, the engine reads it again first.
	Providers(refresh string) ([]chat.Provider, error)
	// Restart launches an idle engine again in the same conversation, so that it
	// takes what was installed meanwhile; with a turn going on it refuses.
	Restart() error
	// Compact sums up the conversation, taking care of what notes say, and
	// returns once it did; Stop cuts it. With a turn going on it refuses.
	Compact(notes string) error
	// Close ends the engine. It can be repeated.
	Close() error
}

// Options is what an engine is launched with.
type Options struct {
	Dir     string // folder of the conversation
	Model   string // empty leaves the engine's
	Effort  string // thinking level; empty leaves the engine's
	Session string // what the engine goes on by (chat.Event.Session); empty starts one
	// Brief is what the chat knows from the start; empty is nothing.
	Brief string
	// Said is what the person said in the saved conversation, in order: their
	// messages, their answers and what they refused.
	Said []chat.Said
	// Outputs are the whole of those the model got trimmed in the saved
	// conversation, from the oldest.
	Outputs []chat.Kept
}

// Launch starts an engine.
type Launch func(Options) (Engine, error)

// Log is a saved session open for writing, which only this process has.
type Log interface {
	// Append saves an event and returns the record it became. A record with a
	// number was written, even if there is an error too.
	Append(e chat.Event) (session.Record, error)
	// Rename saves a title given by hand, like Append; an empty one removes it.
	Rename(title string) (session.Record, error)
	// Close releases the session.
	Close() error
}

// Store is where sessions are saved.
type Store interface {
	// Create starts the session of h and returns it open for writing.
	Create(h session.Header) (Log, error)
	// Open takes a saved session to go on writing it, closing what was left open
	// in it, and returns what it holds. It fails if somebody else has it.
	Open(dir, id string) (Log, session.Replayed, error)
}
