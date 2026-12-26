package terminal

import (
	"encoding/base64"
	"io"
	"os"
	"strings"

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

// mostPasted is the longest text that is taken from the clipboard, in bytes.
const mostPasted = 1 << 20

// Paste reads the clipboard of the system, or with selection what is selected
// with the mouse. Through ssh they would be those of the other machine: they are
// not read. ErrNotHeld once the terminal is closed or while it is lent.
func (t *Terminal) Paste(selection bool) (string, error) {
	t.mu.Lock()
	held := t.lease != nil
	t.mu.Unlock()
	if !held {
		return "", ErrNotHeld
	}
	remote := os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != ""
	return fromClipboard(selection, remote, systemPaste)
}

// fromClipboard takes a text from system, which reports false if it has no way
// to read it.
func fromClipboard(selection, remote bool, system func(selection bool) (string, bool, error)) (string, error) {
	if remote {
		return "", words.NewFault("terminal.paste.remote")
	}
	text, ok, err := system(selection)
	switch {
	case !ok:
		return "", words.NewFault("terminal.paste.no_program")
	case err != nil:
		return "", err
	case len(text) > mostPasted:
		return "", words.NewFault("terminal.paste.too_long")
	}
	return text, nil
}

// pasteCommand is the program of the system that writes what is in the
// clipboard, or with selection what is selected, nil if there is none that can
// be used.
func pasteCommand(system string, env func(string) string, found func(string) bool, selection bool) []string {
	switch {
	case system == "darwin" && !selection && found("pbpaste"):
		return []string{"pbpaste"}
	case system == "darwin":
	case env("WAYLAND_DISPLAY") != "" && found("wl-paste"):
		command := []string{"wl-paste", "--no-newline", "--type", "text"}
		if selection {
			command = append(command, "--primary")
		}
		return command
	case env("DISPLAY") != "" && found("xclip"):
		from := "clipboard"
		if selection {
			from = "primary"
		}
		return []string{"xclip", "-selection", from, "-o"}
	}
	return nil
}

// nothingCopied reports whether what such a program said, on failing, is that
// there is no text to read.
func nothingCopied(said string) bool {
	for _, empty := range []string{"Nothing is copied", "No selection", "not available"} {
		if strings.Contains(said, empty) {
			return true
		}
	}
	return false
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
