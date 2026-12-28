package pi

import (
	"cmp"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// The review of an action goes by what the person wrote or chose in nxy and Pi
// delivered. A message that waits to be delivered can only restrict, and what
// comes of the model or of an extension authorizes nothing.

// heard is one thing of the person.
type heard struct {
	text string // written or chosen by them; "" for a no without a reason
	// about is what they answered or refused: information, not their words.
	about   string
	refused bool
}

// sentWords is a message Pi was given and did not deliver yet.
type sentWords struct {
	text string // as the person wrote it
	as   string // as Pi holds it once expanded; "" until it is known
}

func (w *sentWords) held() string { return cmp.Or(w.as, w.text) }

// said is what the person said in a Session.
type said struct {
	heard   []heard // in order
	waiting []*sentWords
	news    int // how many times they said something
}

func (s *said) expect(text string) *sentWords {
	w := &sentWords{text: text}
	s.waiting = append(s.waiting, w)
	s.news++
	return w
}

// forget drops a message that will not be delivered.
func (s *said) forget(w *sentWords) {
	s.waiting = slices.DeleteFunc(s.waiting, func(other *sentWords) bool { return other == w })
}

// find is the message that waits which Pi holds or delivers as that text, -1 if
// none, leaving out those in used.
func (s *said) find(text string, used map[*sentWords]bool) int {
	i := slices.IndexFunc(s.waiting, func(w *sentWords) bool { return !used[w] && w.held() == text })
	if i >= 0 {
		return i
	}
	return s.expanded(text, used)
}

// expanded is the command that Pi may have expanded into that text: of a skill,
// the one it names, and else the first one of a template. Whichever it is, what
// counts is what the person wrote, never the text of Pi.
func (s *said) expanded(text string, used map[*sentWords]bool) int {
	const skill = "/skill:"
	name, ofSkill := strings.CutPrefix(text, `<skill name="`)
	name, _, _ = strings.Cut(name, `"`)
	return slices.IndexFunc(s.waiting, func(w *sentWords) bool {
		switch {
		case used[w] || w.as != "":
			return false
		case ofSkill:
			command, _, _ := strings.Cut(w.text, " ")
			return command == skill+name
		}
		return strings.HasPrefix(w.text, "/") && !strings.HasPrefix(w.text, skill)
	})
}

// queued learns how Pi holds what it expanded, from its queue.
func (s *said) queued(q chat.Pending) {
	used := map[*sentWords]bool{}
	var unknown []string
	for _, text := range slices.Concat(q.Steering, q.FollowUp) {
		if i := slices.IndexFunc(s.waiting, func(w *sentWords) bool { return !used[w] && w.held() == text }); i >= 0 {
			used[s.waiting[i]] = true
		} else {
			unknown = append(unknown, text)
		}
	}
	for _, text := range unknown {
		if i := s.expanded(text, used); i >= 0 {
			s.waiting[i].as = text
			used[s.waiting[i]] = true
		}
	}
}

// drop forgets the message Pi holds as that text.
func (s *said) drop(text string) {
	if i := s.find(text, nil); text != "" && i >= 0 {
		s.waiting = slices.Delete(s.waiting, i, i+1)
	}
}

// delivered confirms the message Pi delivers as that text, and returns it as the
// person wrote it; "" if it did not leave nxy.
func (s *said) delivered(text string) string {
	i := s.find(text, nil)
	if i < 0 {
		return ""
	}
	written := s.waiting[i].text
	s.waiting = slices.Delete(s.waiting, i, i+1)
	s.heard = append(s.heard, heard{text: written})
	return written
}

// answered keeps what the person chose or wrote on a question, and what they
// refused. A yes to a permission is for that call alone and says nothing.
func (s *said) answered(q *question, a chat.Answer) {
	value := a.Value
	if a.Cancelled {
		value = ""
	}
	yes := !a.Cancelled && a.Confirmed != nil && *a.Confirmed
	switch {
	case q.options != nil: // of nxy_ask
		if strings.TrimSpace(value) != "" {
			s.heard = append(s.heard, heard{text: value, about: q.about})
			s.news++
		}
	case (q.kind == chat.AskPermission || q.kind == chat.AskStuck) && !yes:
		what := string(q.call.Input)
		if command, ok := commandOf(q.call.Tool, q.call.Input); ok {
			what = command
		}
		s.heard = append(s.heard, heard{text: value, about: q.call.Tool + " " + what, refused: true})
		s.news++
	}
}
