package render

import (
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestPlanLimits(t *testing.T) {
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)
	today, monday := time.Date(2026, 5, 20, 18, 40, 0, 0, time.Local), time.Date(2026, 5, 25, 9, 0, 0, 0, time.Local)
	window := func(name string, percent *int, resets *time.Time) chat.LimitWindow {
		return chat.LimitWindow{Window: name, Percent: percent, Resets: resets}
	}
	at := func(provider string, windows ...chat.LimitWindow) View {
		c := talked(36000)
		c.Model = "claude-bridge/opus"
		c.Limits = &chat.PlanLimits{Provider: provider, Windows: windows}
		return View{Chat: c, Title: "Total del carrito", Now: now}
	}
	five := func(percent int) chat.LimitWindow { return window(chat.WindowFiveHours, ptr(percent), &today) }
	week := func(percent int) chat.LimitWindow { return window(chat.WindowWeek, ptr(percent), &monday) }
	line := func(s *screen, has string) string {
		for y := range 44 {
			if r := s.Row(y); strings.Contains(r, has) {
				return strings.Join(strings.Fields(r[strings.Index(r, has):]), " ")
			}
		}
		return ""
	}

	s, raw := drawn(t, at("claude-bridge", five(31), week(42)))
	for has, want := range map[string]string{"Plan": "Plan se renueva", "5 horas": "5 horas 31% 18:40", "semana": "semana 42% lunes 9:00"} {
		if got := line(s, has); got != want {
			t.Errorf("%q, want %q:\n%s", got, want, s.text())
		}
	}
	if strings.Contains(raw, warningColor) {
		t.Error("yellow below 80")
	}
	if got := s.text(); strings.Index(got, "Plan") < strings.Index(got, "Total del carrito") {
		t.Errorf("the plan goes after the conversation:\n%s", got)
	}

	for percent, yellow := range map[int]bool{79: false, 80: true, 91: true} {
		if _, raw := drawn(t, at("claude-bridge", five(percent), week(55))); strings.Contains(raw, warningColor) != yellow {
			t.Errorf("%d%%: yellow = %v", percent, !yellow)
		}
	}

	v := at("claude-bridge", five(31), week(42))
	v.Words = words.New("en")
	s, _ = drawn(t, v)
	for has, want := range map[string]string{"Plan": "Plan resets", "5 hours": "5 hours 31% 18:40", "week": "week 42% Monday 9:00"} {
		if got := line(s, has); got != want {
			t.Errorf("%q, want %q:\n%s", got, want, s.text())
		}
	}

	past := now.Add(-time.Minute)
	for name, v := range map[string]View{
		"other provider": at("anthropic", five(31)),
		"renewed":        at("claude-bridge", window(chat.WindowFiveHours, ptr(31), &past)),
		"no percent":     at("claude-bridge", window(chat.WindowFiveHours, nil, &today)),
		"no time":        at("claude-bridge", window(chat.WindowWeek, ptr(31), nil)),
		"no windows":     at("claude-bridge"),
		"no data":        {Chat: talked(36000), Now: now},
	} {
		if s, _ := drawn(t, v); strings.Contains(s.text(), "Plan") {
			t.Errorf("%s:\n%s", name, s.text())
		}
	}
	// one that is wrong leaves the other
	s, _ = drawn(t, at("claude-bridge", window(chat.WindowFiveHours, nil, &today), week(42)))
	if got := s.text(); !strings.Contains(got, "semana") || strings.Contains(got, "5 horas") {
		t.Errorf("one window:\n%s", got)
	}
}
