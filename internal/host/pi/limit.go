package pi

import (
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// What a limit of use or a need of credits is told as: in the language of the
// person, and once. A warning is told from chat.NearLimit on, and once for each
// window until it renews; the rest waits for the end of the turn, whose failure
// says it if there is one.

// limitsStatus is the status, reserved by nxy, with the headers of a response
// that tell the limits of the plan.
const limitsStatus = "nxy:limites"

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
		if n.percent >= chat.NearLimit {
			s.warnings = append(s.warnings, n)
			s.flushLimit()
		}
		return true
	}
	if s.limit == nil || n.kind <= s.limit.kind {
		s.limit = &n
	}
	s.flushLimit()
	return true
}

// flushLimit tells what is held if no turn or message can still fail of it.
func (s *Session) flushLimit() {
	if s.running || len(s.pending) > 0 {
		return
	}
	s.sayWarnings()
	if s.limit != nil {
		s.sayLimit(*s.takeLimit())
	}
}

// sayWarnings tells the warnings of the provider whose window its headers did
// not warn of.
func (s *Session) sayWarnings() {
	now := time.Now()
	for _, n := range s.warnings {
		window, lasts := n.window, 7*24*time.Hour
		switch window {
		case "seven_day_overage_included":
			window = chat.WindowWeek
		case chat.WindowFiveHours:
			lasts = 5 * time.Hour
		}
		// it does not say when it renews: at most what the window lasts
		if s.firstWarning(s.provider+"/"+window, now, now.Add(lasts)) {
			s.emit(chat.Event{Type: chat.Notice, Level: "warning",
				Text: s.opts.Words.Say("pi.limit.warning", "percent", n.percent, "window", s.window(n))})
		}
	}
	s.warnings = nil
}

// firstWarning notes that window, of a provider, which renews at until, is
// warned of, and says if it was not yet: in this chat or any other.
func (s *Session) firstWarning(window string, now, until time.Time) bool {
	if s.opts.Told == nil {
		s.opts.Told = &Told{}
	}
	return s.opts.Told.firstWarning(window, now, until)
}

// limitsTold takes the headers of limits of a response: it keeps the last of
// each window, tells them if they changed and warns of those that are close.
func (s *Session) limitsTold(text string) {
	var told struct {
		Provider string            `json:"provider"`
		Headers  map[string]string `json:"headers"`
	}
	if json.Unmarshal([]byte(text), &told) != nil {
		return
	}
	now := time.Now()
	last := map[string]chat.LimitWindow{}
	if s.planLimits != nil && s.planLimits.Provider == told.Provider {
		for _, w := range s.planLimits.Windows {
			last[w.Window] = w
		}
	}
	came := false
	limits := chat.PlanLimits{Provider: told.Provider}
	for _, h := range providers[told.Provider].limits {
		used, hasUsed := told.Headers[h.used]
		resets, hasResets := told.Headers[h.resets]
		w, had := last[h.window]
		if hasUsed || hasResets {
			w, had, came = chat.LimitWindow{Window: h.window, Percent: usedPercent(used), Resets: renewal(resets, now)}, true, true
		}
		if had {
			limits.Windows = append(limits.Windows, w)
		}
	}
	if !came || s.planLimits != nil && reflect.DeepEqual(*s.planLimits, limits) {
		return
	}
	s.planLimits = &limits
	s.emit(chat.Event{Type: chat.Limits, Limits: &limits})
	for _, w := range limits.Windows {
		if w.Percent == nil || w.Resets == nil || *w.Percent < chat.NearLimit || !s.firstWarning(told.Provider+"/"+w.Window, now, *w.Resets) {
			continue
		}
		s.emit(chat.Event{Type: chat.Notice, Level: "warning", Text: s.opts.Words.Say("pi.limit.near", "percent", *w.Percent,
			"window", s.window(limitNote{window: w.Window}), "when", s.opts.Words.At(now, *w.Resets))})
	}
}

// usedPercent reads the used part of a window; nil if it makes no sense.
func usedPercent(text string) *int {
	used, err := strconv.ParseFloat(text, 64)
	if err != nil || !(used >= 0 && used <= 1) {
		return nil
	}
	percent := int(math.Round(used * 100))
	return &percent
}

// renewal reads when a window renews; nil if it makes no sense or it passed.
func renewal(text string, now time.Time) *time.Time {
	seconds, err := strconv.ParseInt(text, 10, 64)
	if err != nil || seconds <= now.Unix() {
		return nil
	}
	at := time.Unix(seconds, 0).UTC()
	return &at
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
	s.sayWarnings()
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
