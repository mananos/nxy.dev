package words

import (
	"testing"
	"time"
)

func TestWhen(t *testing.T) {
	// a Wednesday
	now := time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)
	on := func(day, hour, minute int) time.Time { return time.Date(2026, 5, day, hour, minute, 0, 0, time.Local) }
	for _, c := range []struct {
		lang        string
		at          time.Time
		short, said string
	}{
		{"es", on(20, 18, 40), "18:40", "a las 18:40"},
		{"es", on(20, 1, 5), "1:05", "a la 1:05"},
		{"es", on(25, 9, 0), "lunes 9:00", "el lunes a las 9:00"},
		{"es", on(31, 9, 0), "2026-05-31 9:00", "el 2026-05-31 a las 9:00"},
		{"en", on(20, 18, 40), "18:40", "at 18:40"},
		{"en", on(25, 9, 0), "Monday 9:00", "on Monday at 9:00"},
	} {
		w := New(c.lang)
		if got := w.Clock(now, c.at.UTC()); got != c.short {
			t.Errorf("%s: Clock = %q, want %q", c.lang, got, c.short)
		}
		if got := w.At(now, c.at.UTC()); got != c.said {
			t.Errorf("%s: At = %q, want %q", c.lang, got, c.said)
		}
	}
}
