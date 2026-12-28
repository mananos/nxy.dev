package terminal

import (
	"encoding/base64"
	"io"
	"os"
	"slices"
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

// CopyOut is Copy without holding the terminal: out is the one that may be asked
// to take the text, nil if there is none.
func CopyOut(text string, out io.StringWriter) error {
	remote := os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != ""
	if out == nil {
		out = noTerminal{}
	}
	return toClipboard(text, remote, systemCopy, out)
}

// noTerminal is what is asked to take a text when there is no terminal.
type noTerminal struct{}

func (noTerminal) WriteString(string) (int, error) {
	return 0, words.NewFault("terminal.clipboard.none")
}

// mostPasted is the longest text that is taken from the clipboard, in bytes.
const mostPasted = 1 << 20

// mostPastedImage is the longest image that is taken from the clipboard, in
// bytes: more than one of the most pixels that are accepted takes uncompressed.
const mostPastedImage = 256 << 20

// Paste reads the text of the clipboard of the system or, if it holds none, the
// bytes of its image; with selection, the text selected with the mouse. Through
// ssh they would be those of the other machine: they are not read. ErrNotHeld
// once the terminal is closed or while it is lent.
func (t *Terminal) Paste(selection bool) (string, []byte, error) {
	t.mu.Lock()
	held := t.lease != nil
	t.mu.Unlock()
	if !held {
		return "", nil, ErrNotHeld
	}
	remote := os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != ""
	return fromClipboard(selection, remote, systemPaste)
}

// TakesCtrlV reports whether the terminal keeps Ctrl+V for its own paste, as
// Windows Terminal does: with only an image in the clipboard nothing arrives.
func (t *Terminal) TakesCtrlV() bool { return os.Getenv("WT_SESSION") != "" }

// fromClipboard takes from system what there is to paste.
func fromClipboard(selection, remote bool, system func(selection bool) (string, []byte, error)) (string, []byte, error) {
	if remote {
		return "", nil, words.NewFault("terminal.paste.remote")
	}
	text, image, err := system(selection)
	switch {
	case err != nil:
		return "", nil, err
	case len(text) > mostPasted:
		return "", nil, words.NewFault("terminal.paste.too_long")
	case len(image) > mostPastedImage:
		return "", nil, words.NewFault("terminal.paste.image_too_big", "max", mostPastedImage>>20)
	}
	return text, image, nil
}

// noProgram is what is said when there is nothing to read the clipboard with:
// it names what to install for the session there is.
func noProgram(system string, env func(string) string) error {
	switch {
	case system == "linux" && env("WAYLAND_DISPLAY") != "":
		return words.NewFault("terminal.paste.missing", "program", "wl-clipboard")
	case system == "linux" && env("DISPLAY") != "":
		return words.NewFault("terminal.paste.missing", "program", "xclip")
	}
	return words.NewFault("terminal.paste.no_program")
}

// askClipboard reads with the programs of text, the command pasteCommand gave:
// it asks which types there are and then for the text or for the best image. Of
// the selection only the text is read. run gives what a command writes, up to a
// little more than most bytes, and nothing if there is nothing to read.
func askClipboard(text []string, selection bool, run func(command []string, most int) ([]byte, error)) (string, []byte, error) {
	var types []string
	var image func(kind string) []string
	switch {
	case selection:
	case text[0] == "wl-paste":
		types = []string{"wl-paste", "--list-types"}
		image = func(kind string) []string { return []string{"wl-paste", "--no-newline", "--type", kind} }
	case text[0] == "xclip":
		types = []string{"xclip", "-selection", "clipboard", "-t", "TARGETS", "-o"}
		image = func(kind string) []string { return []string{"xclip", "-selection", "clipboard", "-t", kind, "-o"} }
	}
	if types != nil {
		offered, err := run(types, mostPasted)
		if err != nil {
			return "", nil, err
		}
		if kind := bestImage(strings.Fields(string(offered))); kind != "" {
			data, err := run(image(kind), mostPastedImage)
			return "", data, err
		}
	}
	out, err := run(text, mostPasted)
	return string(out), nil, err
}

// bestImage is the type of image to ask for among those offered, empty if there
// is none or if there is a plain text, which goes before.
func bestImage(offered []string) string {
	for _, kind := range offered {
		if kind == "UTF8_STRING" || kind == "STRING" || kind == "TEXT" || strings.HasPrefix(kind, "text/plain") {
			return ""
		}
	}
	for _, kind := range []string{"image/png", "image/jpeg", "image/webp", "image/gif", "image/bmp"} {
		if slices.Contains(offered, kind) {
			return kind
		}
	}
	return ""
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
