package session

import (
	"bytes"
	"errors"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// unfinished is the error of a turn that was still open in the file.
const unfinished = "La charla se cortó antes de que terminara el turno."

// Replayed is what a session file holds.
type Replayed struct {
	Header  Header
	Chat    chat.Chat // as recorded; see Closing
	Last    int       // number of the last record
	Records []Record  // the ones that could be read, in order
	Skipped int       // lines that could not be read
	// Size is the bytes of the whole lines. What follows is a last line that was
	// cut, and has to go before appending.
	Size int
}

// Replay reads a session file. It only fails if the header cannot be read: a
// line that cannot be read is skipped, and a cut last one is discarded.
func Replay(data []byte) (Replayed, error) {
	out := Replayed{Size: bytes.LastIndexByte(data, '\n') + 1}
	if out.Size == 0 {
		return Replayed{}, errors.New("session: empty file or cut header")
	}
	lines := bytes.Split(data[:out.Size-1], []byte("\n"))
	h, err := ReadHeader(lines[0])
	if err != nil {
		return Replayed{}, err
	}
	out.Header = h
	for _, line := range lines[1:] {
		r, err := ReadRecord(line)
		if err != nil {
			out.Skipped++
			continue
		}
		out.Last = max(out.Last, r.N)
		out.Records = append(out.Records, r)
		if r.Event != nil {
			out.Chat.Apply(*r.Event)
		}
	}
	return out, nil
}

// Closing returns the events that close what a conversation nobody is going on
// with left open: the queue, the questions, a compaction and the turn, which
// ends as failed. Applied to c, nothing stays waiting.
func Closing(c chat.Chat) []chat.Event {
	var out []chat.Event
	if len(c.Queue.Steering)+len(c.Queue.FollowUp) > 0 {
		out = append(out, chat.Event{Type: chat.Queue})
	}
	if c.Turn.Running { // ending it closes everything else
		return append(out, chat.Event{Type: chat.TurnEnded, Result: chat.Failed, Text: unfinished, Trouble: chat.TroubleCut})
	}
	for _, it := range c.Items {
		if it.Kind == chat.KindQuestion && it.Open {
			out = append(out, chat.Event{Type: chat.Answered, ID: it.ID, Answer: &chat.Answer{Cancelled: true}})
		}
	}
	if c.Compacting {
		out = append(out, chat.Event{Type: chat.Compacted, Failed: true})
	}
	if c.Retry != nil {
		out = append(out, chat.Event{Type: chat.Retry})
	}
	return out
}
