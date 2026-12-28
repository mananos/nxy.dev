//go:build linux || darwin

package terminal

import "strings"

// The sequences of the title: the terminal keeps the one there is in a stack of
// its own and gives it back; one that does not know them ignores them.
const (
	titleKeep  = "\x1b[22;0t"
	titleStart = "\x1b]0;"
	titleEnd   = "\a"
	titleBack  = "\x1b[23;0t"
	bell       = "\a"
)

// console asks the terminal by what is written to it; a write fails only if the
// terminal is gone.
type console struct{ t *Terminal }

func newWindow(t *Terminal) window { return console{t} }

func (c console) keep()            { _, _ = c.t.control.WriteString(titleKeep) }
func (c console) set(title string) { _, _ = c.t.control.WriteString(titleStart + title + titleEnd) }
func (c console) back()            { _, _ = c.t.control.WriteString(titleBack) }

// chime rings the bell, all a terminal has: the tones differ by how many times.
func (c console) chime(tone string) {
	rings := 1
	switch tone {
	case "double":
		rings = 2
	case "low":
		rings = 3
	}
	_, _ = c.t.control.WriteString(strings.Repeat(bell, rings))
}
