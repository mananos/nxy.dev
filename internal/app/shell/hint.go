package shell

import "time"

// How long the hint over the box stays: what only tells, less than what went
// wrong. That of something under way stays until it ends.
const (
	infoFor  = 5 * time.Second
	errorFor = 20 * time.Second
)

// say tells something in the hint, which soon goes.
func (s *shell) say(text string) { s.hint, s.fades = text, time.After(s.InfoFor) }

// warn tells what went wrong, which stays longer.
func (s *shell) warn(text string) { s.hint, s.fades = text, time.After(s.ErrorFor) }

// underWay tells what is being done: it stays until another hint takes its place.
func (s *shell) underWay(text string) { s.hint, s.fades = text, nil }

// unhint takes the hint away.
func (s *shell) unhint() { s.underWay("") }

// ongoing is what is told of the install or the download under way, whenever no
// other hint covers it.
func (s *shell) ongoing() string {
	switch {
	case s.installing != "":
		return s.Words.Say("shell.supply.installing", "provider", s.installing)
	case s.downloading != "":
		return s.Words.Say("shell.update.downloading", "version", s.downloading)
	}
	return ""
}
