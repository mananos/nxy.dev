package terminal

import (
	"strings"
	"unicode"
)

// window is what tells a person who looks elsewhere: the title of the window of
// the terminal and a sound. Each system has its own.
type window interface {
	keep()             // the title there is now, before the first set
	set(title string)  // the title
	back()             // gives back the title kept
	chime(tone string) // a short sound: soft, low or double
}

// Title sets the title of the window, without its control characters; the one of
// before is back once the terminal is lent or closed. It does nothing then.
func (t *Terminal) Title(title string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lease == nil {
		return
	}
	title = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, title)
	if !t.titled {
		t.window.keep()
		t.titled = true
	}
	t.window.set(title)
}

// Chime sounds once with a tone, soft, low or double, and any other is soft; not
// while the terminal is lent or closed.
func (t *Terminal) Chime(tone string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lease != nil {
		t.window.chime(tone)
	}
}

// untitle gives back the title of before, if another was set.
func (t *Terminal) untitle() {
	if t.titled {
		t.window.back()
		t.titled = false
	}
}
