package pi

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"sync"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// maxLine is the longest record that is read, without its line ending.
const maxLine = 16 << 20

// readLines gives line every JSONL record of r. Records are cut only at LF,
// because U+2028 and U+2029 are valid inside a JSON string, and lose a final
// CR. One longer than maxLine is discarded up to its LF and reported to
// dropped, unless it is one that is not read, and reading goes on. The slice given to line is only valid during
// the call. It returns nil at the end of r.
func readLines(r io.Reader, line func([]byte), dropped func()) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	over, unread := false, false
	for {
		chunk, err := br.ReadSlice('\n')
		if !over {
			buf = append(buf, chunk...)
			if len(buf) > maxLine+len("\r\n") {
				over, unread = true, wholeTurn(buf)
				buf = nil
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		record := bytes.TrimSuffix(bytes.TrimSuffix(buf, []byte("\n")), []byte("\r"))
		switch {
		case over || len(record) > maxLine:
			if !unread && !wholeTurn(record) {
				dropped()
			}
		case len(buf) > 0:
			line(record)
		}
		buf, over, unread = buf[:0], false, false
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// wholeTurn says that a record repeats the messages of a turn or of a run, with
// the data of their images: nxy does not read it, so losing it is not told.
func wholeTurn(record []byte) bool {
	return bytes.HasPrefix(record, []byte(`{"type":"agent_end"`)) || bytes.HasPrefix(record, []byte(`{"type":"turn_end"`))
}

// outbox is a queue without a limit between who produces and a goroutine that
// delivers, so that a slow destination never holds the producer back.
type outbox[T any] struct {
	mu     sync.Mutex
	items  []T
	closed bool
	wake   chan struct{}
}

func newOutbox[T any]() *outbox[T] { return &outbox[T]{wake: make(chan struct{}, 1)} }

func (o *outbox[T]) push(v T) {
	o.mu.Lock()
	if !o.closed {
		o.items = append(o.items, v)
	}
	o.mu.Unlock()
	o.signal()
}

// close lets drain return once it delivered what is left.
func (o *outbox[T]) close() {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	o.signal()
}

func (o *outbox[T]) signal() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// drain gives deliver every item in order, until the outbox is closed and empty
// or deliver gives up. It must have only one caller.
func (o *outbox[T]) drain(deliver func(T) bool) {
	for {
		o.mu.Lock()
		items, closed := o.items, o.closed
		o.items = nil
		o.mu.Unlock()
		for _, v := range items {
			if !deliver(v) {
				return
			}
		}
		if len(items) == 0 {
			if closed {
				return
			}
			<-o.wake
		}
	}
}

// writeLines writes to w what is pushed to the returned outbox, from a goroutine
// of its own: a process that does not read its stdin blocks only that one.
// Closing the outbox closes w once everything was written.
func writeLines(w io.WriteCloser) *outbox[[]byte] {
	o := newOutbox[[]byte]()
	go func() {
		defer w.Close()
		o.drain(func(line []byte) bool {
			_, err := w.Write(line)
			return err == nil // a broken pipe: the process is leaving
		})
	}()
	return o
}

// lineTooLong is the notice of a record that readLines dropped.
func lineTooLong(w *words.Words) chat.Event {
	return warning(w.Say("pi.line_too_long", "max", maxLine>>20))
}

func warning(text string) chat.Event {
	return chat.Event{Type: chat.Notice, Level: "warning", Text: text}
}
