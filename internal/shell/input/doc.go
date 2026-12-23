// Package input turns what a terminal sends into keys and keeps the box where the
// message is written: several lines, paste, history of what was sent.
//
// It is pure: it does not open a terminal, change its mode, read, time out or
// draw. The caller reads the bytes, asks the terminal for bracketed paste, waits
// EscWait when the Decoder is Pending and renders the Box.
package input
