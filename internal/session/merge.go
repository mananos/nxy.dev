package session

import (
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// block names what a piece is part of. Type is Text, Thinking or ToolOutput.
type block struct {
	typ chat.Type
	id  string
}

// Merger turns the events of a conversation into the ones worth saving, which
// give the same snapshot: it joins the pieces in a row of a block, drops text
// that was already written and keeps only what was added to a text that grew.
// The zero value is ready to use; it is not safe for concurrent use.
type Merger struct {
	running bool
	written map[block]string // the text of each block of the turn
	tools   map[string]bool  // the tools started in the turn
	pending *chat.Event
}

// Add takes the next event and returns the ones to write now. Pieces wait for
// the next event of another kind or block, or for Flush.
func (m *Merger) Add(e chat.Event) []chat.Event {
	switch e.Type {
	case chat.Text, chat.Thinking, chat.ToolOutput:
		return m.piece(e)
	case chat.TurnStarted:
		if !m.running {
			m.running = true
			m.forget()
		}
	case chat.TurnEnded:
		m.running = false
		m.forget()
	case chat.ToolStarted:
		if !m.tools[e.ID] {
			if m.tools == nil {
				m.tools = map[string]bool{}
			}
			m.tools[e.ID] = true
			// what came before the tool started is not in the snapshot
			delete(m.written, block{chat.ToolOutput, e.ID})
		}
	case chat.ToolEnded:
		k := block{chat.ToolOutput, e.ID}
		if old, known := m.written[k]; known && e.Delta == "" && strings.HasPrefix(e.Text, old) {
			m.written[k] = e.Text
			e.Delta, e.Text = e.Text[len(old):], ""
		}
	}
	return append(m.Flush(), e)
}

// Flush returns what is waiting to be written.
func (m *Merger) Flush() []chat.Event {
	if m.pending == nil {
		return nil
	}
	e := *m.pending
	m.pending = nil
	return []chat.Event{e}
}

func (m *Merger) forget() { m.written, m.tools = nil, nil }

// piece adds a Delta to its block, or replaces the block with a Text.
func (m *Merger) piece(e chat.Event) []chat.Event {
	k := block{e.Type, e.ID}
	old, known := m.written[k]
	if m.written == nil {
		m.written = map[block]string{}
	}
	switch {
	case e.Delta != "":
		e.Text = ""
		m.written[k] = old + e.Delta
	case known && (e.Text == "" || e.Text == old):
		return nil
	default:
		m.written[k] = e.Text
		if known && strings.HasPrefix(e.Text, old) {
			e.Delta, e.Text = e.Text[len(old):], ""
		}
	}
	p := m.pending
	if p == nil || (block{p.Type, p.ID}) != k {
		out := m.Flush()
		m.pending = &e
		return out
	}
	switch {
	case e.Delta == "": // a replacement makes what waited useless
		m.pending = &e
	case p.Delta != "":
		p.Delta += e.Delta
	default:
		p.Text += e.Delta
	}
	return nil
}
