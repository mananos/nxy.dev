package pi

import "github.com/mananos/nxy.dev/v2/internal/chat"

// What a limit of use or a need of credits is told as: in the language of the
// person, and once. A warning is told from warnFrom on; the rest waits for the
// end of the turn, whose failure says it if there is one.

// warnFrom is the used part of a limit, in percent, from which it is told.
const warnFrom = 80

// limitWindows are the keys of the names of the windows of a limit.
var limitWindows = map[string]string{
	"five_hour":                  "pi.limit.window.five_hour",
	"seven_day":                  "pi.limit.window.seven_day",
	"seven_day_overage_included": "pi.limit.window.seven_day",
	"seven_day_opus":             "pi.limit.window.seven_day_opus",
	"seven_day_sonnet":           "pi.limit.window.seven_day_sonnet",
	"overage":                    "pi.limit.window.overage",
}

// readLimit reads a text as the chosen provider writes of its limits.
func (s *Session) readLimit(text string) (limitNote, bool) {
	read := providers[s.provider].limit
	if read == nil {
		return limitNote{}, false
	}
	return read(text)
}

func (s *Session) window(n limitNote) string {
	if key, ok := limitWindows[n.window]; ok {
		return s.opts.Words.Say(key)
	}
	return s.opts.Words.Say("pi.limit.window.other")
}

// limitNotified takes a notification of the provider about its limits, and says
// if it was one.
func (s *Session) limitNotified(message string) bool {
	n, ok := s.readLimit(message)
	if !ok {
		return false
	}
	if n.kind == limitWarning {
		if n.percent >= warnFrom {
			s.emit(chat.Event{Type: chat.Notice, Level: "warning",
				Text: s.opts.Words.Say("pi.limit.warning", "percent", n.percent, "window", s.window(n))})
		}
		return true
	}
	if s.limit == nil || n.kind <= s.limit.kind {
		s.limit = &n
	}
	s.flushLimit()
	return true
}

// flushLimit tells the limit held if no turn or message can still fail of it.
func (s *Session) flushLimit() {
	if s.limit != nil && !s.running && len(s.pending) == 0 {
		s.sayLimit(*s.takeLimit())
	}
}

func (s *Session) takeLimit() *limitNote {
	n := s.limit
	s.limit = nil
	return n
}

// sayLimit is the notice of a limit that made nothing fail.
func (s *Session) sayLimit(n limitNote) {
	e := chat.Event{Type: chat.Notice, Level: "warning", Trouble: chat.TroubleLimit}
	switch n.kind {
	case limitExtra:
		e.Text = s.opts.Words.Say("pi.limit.extra", "window", s.window(n))
	case limitBilled:
		e.Trouble, e.Text = chat.TroubleCredits, s.opts.Words.Say("pi.limit.billed")
	default:
		e.Text = s.reachedText(n)
	}
	s.emit(e)
}

func (s *Session) reachedText(n limitNote) string {
	if n.resets == "" {
		return s.opts.Words.Say("pi.limit.reached", "window", s.window(n))
	}
	return s.opts.Words.Say("pi.limit.reached_until", "window", s.window(n), "time", n.resets)
}

// limitFailure is the kind and the text of a failure that is of a limit or of
// credits, joined with the limit held during it, if there is one; false if the
// failure is of something else.
func (s *Session) limitFailure(t chat.Trouble, why string, held *limitNote) (chat.Trouble, string, bool) {
	n, read := s.readLimit(why)
	switch {
	case read && n.kind != limitWarning:
		if held != nil && held.kind == limitReached && n.resets == "" {
			n.resets = held.resets
		}
	case t != chat.TroubleLimit && t != chat.TroubleCredits && (t != chat.TroubleOther || held == nil):
		return "", "", false
	case held != nil:
		n = *held
	case t == chat.TroubleCredits:
		n = limitNote{kind: limitBilled}
	default:
		n = limitNote{kind: limitUnknown}
	}
	switch n.kind {
	case limitBilled:
		return chat.TroubleCredits, s.opts.Words.Say("pi.limit.credits"), true
	case limitUnknown:
		return chat.TroubleLimit, s.opts.Words.Say("pi.limit.generic"), true
	}
	return chat.TroubleLimit, s.reachedText(n), true
}

// limitEnded joins the limit held during a turn with how the turn ended.
func (s *Session) limitEnded(e *chat.Event) {
	held := s.takeLimit()
	if e.Result == chat.Failed {
		if t, why, ok := s.limitFailure(e.Trouble, e.Text, held); ok {
			e.Trouble, e.Text = t, why
			return
		}
	}
	if held != nil {
		s.sayLimit(*held)
	}
}
