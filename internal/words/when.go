package words

import (
	"fmt"
	"time"
)

var weekdays = [...]string{
	time.Sunday: "shell.day.sunday", time.Monday: "shell.day.monday", time.Tuesday: "shell.day.tuesday",
	time.Wednesday: "shell.day.wednesday", time.Thursday: "shell.day.thursday", time.Friday: "shell.day.friday",
	time.Saturday: "shell.day.saturday",
}

// Weekday is the name of a day of the week.
func (w *Words) Weekday(d time.Weekday) string { return w.Say(weekdays[d]) }

// Clock is when something to come happens, in few cells: the hour if it is
// today, and else the day too. Both go by the local time.
func (w *Words) Clock(now, at time.Time) string {
	day, hour := w.dayHour(now, at)
	if day == "" {
		return hour
	}
	return w.Say("when.day_time", "day", day, "time", hour)
}

// At is Clock as part of a sentence.
func (w *Words) At(now, at time.Time) string {
	day, hour := w.dayHour(now, at)
	said := w.Say("when.at", "time", hour)
	if at.Local().Hour() == 1 { // Spanish says it in singular
		said = w.Say("when.at_one", "time", hour)
	}
	if day == "" {
		return said
	}
	return w.Say("when.on_day", "day", day, "at", said)
}

// dayHour are the day of at, "" if it is that of now, and its hour. A day of
// the coming week is said by its name, a farther one by its date.
func (w *Words) dayHour(now, at time.Time) (day, hour string) {
	now, at = now.Local(), at.Local()
	hour = fmt.Sprintf("%d:%02d", at.Hour(), at.Minute())
	// by the calendar, where a day is not always 24 hours
	date := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	switch days := int(date(at).Sub(date(now)) / (24 * time.Hour)); {
	case days == 0:
		return "", hour
	case days > 0 && days <= 7:
		return w.Weekday(at.Weekday()), hour
	}
	return at.Format(time.DateOnly), hour
}
