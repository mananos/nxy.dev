package session

import (
	"strings"
	"time"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// maxTitle is the characters of a title.
const maxTitle = 80

// Summary is what a list shows of a session, added up record by record, so it
// can be saved and go on from where it was.
type Summary struct {
	First   string      `json:"first,omitempty"` // the first message, clipped
	Named   string      `json:"named,omitempty"` // the title given by hand
	Running bool        `json:"running,omitempty"`
	Result  chat.Result `json:"result,omitempty"` // of the last turn
	Model   string      `json:"model,omitempty"`
	Usage   chat.Spend  `json:"usage"`
	Updated time.Time   `json:"updated"` // last event
}

// Entry is a session in a list.
type Entry struct {
	Header  Header // only the ID if Err is not nil
	Summary Summary
	Err     error // it cannot be read: damaged, or of a newer version
}

// NewSummary is the summary of a session with no records.
func NewSummary(h Header) Summary { return Summary{Updated: h.Created} }

// Title is the one given by hand, or else the first message.
func (s Summary) Title() string {
	if s.Named != "" {
		return s.Named
	}
	return s.First
}

// Add takes the next record. Neither renaming nor making the starting text is
// activity.
func (s *Summary) Add(r Record) {
	if r.Title != nil {
		s.Named = clip(*r.Title)
	}
	if r.Event == nil {
		return
	}
	if r.Event.Type != chat.Briefed {
		s.Updated = r.At
	}
	if r.Event.Type == chat.User && s.First == "" {
		s.First = clip(r.Event.Text)
	}
	c := chat.Chat{Turn: chat.Turn{Running: s.Running, Result: s.Result}, Model: s.Model, Usage: s.Usage}
	c.Apply(*r.Event)
	s.Running, s.Result, s.Model, s.Usage = c.Turn.Running, c.Turn.Result, c.Model, c.Usage
}

// clip makes one line of at most maxTitle characters.
func clip(text string) string {
	line := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.Join(strings.Fields(text), " ")))
	return strings.TrimSpace(string(line[:min(len(line), maxTitle)]))
}
