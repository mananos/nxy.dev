// Package shell is the conversation in the terminal: it reads keys, follows
// what is said and draws it. It knows neither the engine, nor the disk, nor the
// console: they come through the interfaces of this file.
package shell

import (
	"context"
	"io"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/session"
)

// Screen is the terminal, already in raw mode.
type Screen interface {
	io.Writer
	// Input gives what is typed. It is closed when the terminal is gone.
	Input() <-chan []byte
	// Size is the size of the visible window.
	Size() (cols, rows int, err error)
	// Full turns the full screen on or off: another screen, the mouse and no
	// cursor. Off, what the terminal showed before is back.
	Full(on bool) error
	// Title sets the title of the window of the terminal, until it is lent or
	// closed, which gives the one of before back.
	Title(title string)
	// Chime sounds once, short, with one of the tones: soft, low or double.
	Chime(tone string)
	// Copy puts a text in the clipboard. It may take long.
	Copy(text string) error
	// Paste reads the text of the clipboard or, if it holds none, the bytes of
	// its image; with selection, the text selected with the mouse. Both empty if
	// there is nothing. It may take long.
	Paste(selection bool) (text string, image []byte, err error)
	// TakesCtrlV reports whether the terminal keeps Ctrl+V for its own paste.
	TakesCtrlV() bool
	// Lend leaves the terminal as it was, calls run, which may give it to another
	// program, and takes it back, without what was typed meanwhile. An error
	// means run was not called, or that the terminal could not be taken back.
	Lend(run func()) error
}

// Files are the files of the project that an @ offers, by their path from the
// folder.
type Files interface {
	// List gives them. It may take long, like Read.
	List(ctx context.Context) []string
	// Read gives what one of them holds: never one with keys or from outside the
	// folder.
	Read(name string) ([]byte, error)
	// ReadPath gives what a file named by hand holds, by its full path, also from
	// outside the folder: never one with keys or of the network.
	ReadPath(path string) ([]byte, error)
}

// Viewer is what Files also is when an image can be shown with the viewer of
// the system.
type Viewer interface {
	// OpenImage shows it, without waiting for the viewer. It may take long.
	OpenImage(image chat.Image) error
}

// Entered is how the program of a provider ended, after signing in or not.
type Entered struct {
	Code        int
	Interrupted bool // there was a Ctrl+C while it ran
}

// Chat is the conversation going on, which is saved as a session.
type Chat interface {
	// Snapshot is the conversation as saved, and the number of the last record
	// in it, to Follow from.
	Snapshot() (chat.Chat, int)
	// Follow gives the records saved after from. It is closed once there will be
	// no more, or when ctx is cancelled.
	Follow(ctx context.Context, from int) <-chan session.Record
	// Send gives the engine a message, with the images of its tags in order. It
	// may take long.
	Send(text string, images ...chat.Image) error
	// SendLater is Send for a message that waits for the running turn to end.
	SendLater(text string, images ...chat.Image) error
	// Answer replies to an open question. It may take long.
	Answer(id string, a chat.Answer) error
	// Withdraw takes a message out of the queue, without stopping anything; false
	// if it was used already. It may take long.
	Withdraw(text string, later bool) (bool, error)
	// Stop ends the running turn and returns what was waiting in the queue. It
	// may take long.
	Stop() chat.Pending
	// Models lists the models configured. It may take long, like the rest.
	Models() ([]chat.ModelInfo, error)
	// SetModel changes the model, also in the middle of a turn.
	SetModel(provider, id string) error
	// Efforts lists the thinking levels of the model in use.
	Efforts() ([]string, error)
	// SetEffort changes the thinking level.
	SetEffort(level string) error
	// SetMode changes how much is asked about, also in the middle of a turn.
	SetMode(m chat.Mode) error
	// Commands lists the commands the engine takes in a message, without the /.
	Commands() ([]chat.CommandInfo, error)
	// Rename gives the conversation a title.
	Rename(title string) error
	// Title is the one given by hand, or else the first message; empty if there
	// is neither.
	Title() string
	// Providers lists the providers that can be signed in to; with the id of one
	// in refresh, the engine reads it again first.
	Providers(refresh string) ([]chat.Provider, error)
	// Restart launches an idle engine again, so that it takes what was installed
	// meanwhile. It may take long.
	Restart() error
	// Compact sums up the conversation, taking care of what notes say. It takes
	// long, and Stop cuts it.
	Compact(notes string) error
}

// Supply is what has to be installed before a provider can be used.
type Supply struct {
	Items  []SupplyItem
	Notice string // what to know before saying yes; empty says nothing
	ByHand string // the command that does it by hand
	// Install installs it; if it fails, or ctx is cancelled, nothing is left half
	// done. It takes long.
	Install func(ctx context.Context) error
}

// SupplyItem is one of the things installed.
type SupplyItem struct {
	Name, Version string
	From, Folder  string // where it comes from and where it goes
	Size          int    // MB on disk
}

// Sessions are the saved conversations of the folder of the shell.
type Sessions interface {
	// List gives them, the last active first.
	List() ([]session.Entry, error)
	// Sent gives the last n different messages of the person in them, the oldest
	// first. It may take long.
	Sent(n int) ([]string, error)
	// Switch goes on with a saved one and closes the one going on. If it cannot,
	// that one stays as it was. It may take long.
	Switch(id string) (Opened, error)
	// Delete removes a saved one and what its engine keeps of it; the one going
	// on, or open elsewhere, it refuses with why. warning tells that the copy of
	// the engine was left as it is. It may take long.
	Delete(id string) (warning, err error)
}

// Opened is the conversation switched to.
type Opened struct {
	ID      string
	Chat    Chat
	Mode    chat.Mode // the one its engine was launched with; empty is chat.ModeManual
	Missing bool      // its model cannot be used: another one has to be chosen
	Asked   string    // that model; empty for the one of the conversation
	// NoProvider: there is no provider ready, one has to be signed in to.
	NoProvider bool
	Warning    error // of closing the one left
	// Notice is shown in the chat on switching, and not saved, like
	// Config.Warning; empty says nothing.
	Notice string
}

// Memory is that of the project the shell is on: its rules and learnings, and
// those of all the projects of the person.
type Memory interface {
	// List may take long.
	List(ctx context.Context) (Memories, error)
	// Delete removes a rule or a learning by its id and returns its name.
	Delete(ctx context.Context, ref string) (string, error)
}

// Memories is all that is remembered.
type Memories struct {
	Rules           []memory.Rule
	GlobalRules     []memory.Rule
	GlobalLearnings []memory.Learning
	Learnings       []memory.Learning
}

// Settings are the options of the person that /config shows and changes.
type Settings interface {
	// List gives them as they rule. err says why none can be changed, and they
	// come with it. It may take long, like the rest.
	List() ([]Setting, error)
	// Set saves the value of one for the person.
	Set(id string, value any) error
	// Reset takes out what the person saved of one.
	Reset(id string) error
}

// Setting is one option.
type Setting struct {
	ID      string
	Value   any   // the one that rules
	Options []any // those it can take, in order
	Origin  SettingOrigin
	Bell    bool // it is a tone where there is only the bell of the terminal
	// Choices are what the values of a list are called, where the catalog does
	// not say it.
	Choices []Choice
	Yes     bool // there is a yes to search the web, which Reset takes back
}

// Choice is one of the values of a list.
type Choice struct {
	Value, Name string
	Group       string // of a model, what its provider is called
	// Needs is what a searcher asks for: "key", "account" (a key or an account),
	// "server" (the address of one of the person) or empty, nothing.
	Needs string
}

// SettingOrigin is whose the value of an option is.
type SettingOrigin int

const (
	FactorySetting SettingOrigin = iota // nobody set it
	OwnSetting                          // the person
	ProjectSetting                      // the config of the repo, over that of the person
)

// Updates knows of new versions of the shell.
type Updates interface {
	// Newer is a version that is higher than the one running, or empty. It may
	// take long.
	Newer(ctx context.Context) string
	// Offer asks what there is to install. It may take long.
	Offer(ctx context.Context) (Offer, error)
}

// Offer is what there is to update to.
type Offer struct {
	Current, Channel string
	Version          string // the one to install; empty if there is nothing to download
	NoStable         bool   // there is nothing because no stable one has a shell yet
	Notes            []Note
	// Take downloads Version and leaves it for the next time the shell is
	// opened; if it fails, or ctx is cancelled, all stays as it was. It takes long.
	Take func(ctx context.Context) error
}

// Note is what changes in one version: its text, or else the link to read it.
type Note struct {
	Version, Text, Link string
}
