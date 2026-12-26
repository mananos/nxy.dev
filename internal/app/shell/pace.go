package shell

import (
	"slices"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// The text of the model comes in pieces, every so often. Each is not shown at
// once but spread over the frames that follow, so that it flows.

// spread is over how long a piece is shown: about what goes from one to the
// next.
const spread = 100 * time.Millisecond

// pace is how far the text of the turn is shown.
type pace struct {
	runs   map[int]run // by item of the conversation
	behind bool        // some of it is still to be shown
	// cuts is the copy of the items where they are cut, made for the turn that
	// starts at start; asked were then the open questions
	cuts  []chat.Item
	start int
	asks  chat.OpenQuestions
	asked []int
}

// run takes the bytes shown of a text from from to to, starting at since.
type run struct {
	from, to int
	since    time.Time
}

func (r run) at(now time.Time) int {
	gone := now.Sub(r.since)
	if gone >= spread {
		return r.to
	}
	return r.from + int(int64(r.to-r.from)*int64(gone)/int64(spread))
}

// show is c with the text of the turn as far as it is to be seen at now; whole
// shows all of it. c is not changed.
func (p *pace) show(c chat.Chat, now time.Time, whole bool) chat.Chat {
	p.behind = false
	if !c.Turn.Running {
		p.runs = nil
		return c
	}
	if p.runs == nil {
		p.runs = map[int]run{}
	}
	cloned := false
	for i := c.Turn.Start; i < len(c.Items); i++ {
		it := c.Items[i]
		if it.Kind != chat.KindText && it.Kind != chat.KindThinking {
			continue
		}
		total := len(it.Text)
		r := p.runs[i]
		switch {
		// what is followed is drawn once and for all: it goes whole
		case whole || followed(c, i):
			r = run{from: total, to: total}
		case total != r.to: // the first of it shows on this same frame
			r = run{from: min(r.at(now), total), to: total, since: now.Add(-frameEvery)}
		}
		p.runs[i] = r
		n := r.at(now)
		if n >= total {
			continue
		}
		for n > 0 && !utf8.RuneStart(it.Text[n]) {
			n--
		}
		if !cloned {
			c.Items, cloned = p.copy(c), true
		}
		c.Items[i].Text, p.behind = it.Text[:n], true
	}
	return c
}

// copy are the items of c, to be cut. Those before the turn are only copied
// once: of them, only a question that was open changes.
func (p *pace) copy(c chat.Chat) []chat.Item {
	start := c.Turn.Start
	if p.cuts == nil || start != p.start || len(c.Items) < len(p.cuts) {
		p.cuts, p.start = append(p.cuts[:0], c.Items...), start
	} else {
		p.cuts = append(p.cuts[:start], c.Items[start:]...)
		for _, i := range p.asked {
			p.cuts[i] = c.Items[i]
		}
	}
	p.asked = append(p.asked[:0], p.asks.Of(c)...)
	return p.cuts
}

// followed reports whether something comes after the text at i, other than what
// comes in the middle of it.
func followed(c chat.Chat, i int) bool {
	return slices.ContainsFunc(c.Items[i+1:], func(next chat.Item) bool {
		return next.Kind != chat.KindNotice && next.Kind != chat.KindQuestion
	})
}

// paced is c as it is to be seen at now. All of it is at once on a stop or a
// question, and without animation.
func (s *shell) paced(c chat.Chat, now time.Time) chat.Chat {
	return s.pace.show(c, now, s.NoColor || s.NoAnimation || s.msgs.stopping || s.asks.current != nil)
}
