package terminal

import (
	"encoding/base64"
	"io"
	"os"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// mostAsked is the longest text, in base64, that terminals take in their
// clipboard when asked to.
const mostAsked = 100_000

// Copy puts a text in the clipboard of the system; through ssh, or if the system
// has no way to, the terminal is asked to take it (OSC 52), which it does not
// answer. ErrNotHeld once the terminal is closed or while it is lent.
func (t *Terminal) Copy(text string) error {
	t.mu.Lock()
	held := t.lease != nil
	t.mu.Unlock()
	if !held {
		return ErrNotHeld
	}
	remote := os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != ""
	return toClipboard(text, remote, systemCopy, t.control)
}

// toClipboard gives text to system, which reports false if it has no clipboard,
// or else asks for it on terminal.
func toClipboard(text string, remote bool, system func(string) (bool, error), terminal io.StringWriter) error {
	if !remote {
		if ok, err := system(text); ok {
			return err
		}
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	if len(encoded) > mostAsked {
		return words.NewFault("terminal.clipboard.too_long")
	}
	_, err := terminal.WriteString("\x1b]52;c;" + encoded + "\x07")
	return err
}

// clipboardCommand is the program of the system that takes the clipboard from
// its input, nil if there is none that can be used.
func clipboardCommand(system string, env func(string) string, found func(string) bool) []string {
	switch {
	case system == "darwin" && found("pbcopy"):
		return []string{"pbcopy"}
	case system == "darwin":
	case env("WAYLAND_DISPLAY") != "" && found("wl-copy"):
		return []string{"wl-copy"}
	case env("DISPLAY") != "" && found("xclip"):
		return []string{"xclip", "-selection", "clipboard"}
	}
	return nil
}
