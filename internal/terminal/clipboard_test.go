package terminal

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestPaste: which program reads the clipboard or the selection, and what is
// said when it cannot be read. The clipboard of the person is not touched.
func TestPaste(t *testing.T) {
	all := func(string) bool { return true }
	for _, c := range []struct {
		system, wayland, display string
		selection                bool
		want                     string
	}{
		{"darwin", "", "", false, "pbpaste"},
		{"darwin", "", "", true, ""},
		{"linux", "w", ":0", false, "wl-paste --no-newline --type text"},
		{"linux", "w", ":0", true, "wl-paste --no-newline --type text --primary"},
		{"linux", "", ":0", false, "xclip -selection clipboard -o"},
		{"linux", "", ":0", true, "xclip -selection primary -o"},
		{"linux", "", "", false, ""},
	} {
		env := map[string]string{"WAYLAND_DISPLAY": c.wayland, "DISPLAY": c.display}
		got := pasteCommand(c.system, func(k string) string { return env[k] }, all, c.selection)
		if !slices.Equal(got, strings.Fields(c.want)) {
			t.Errorf("%+v: %q", c, got)
		}
	}

	refused := errors.New("refused")
	for name, c := range map[string]struct {
		remote, none bool
		text         string
		err          error
		want, fault  string
	}{
		"the text":       {text: "hola", want: "hola"},
		"the longest":    {text: strings.Repeat("a", mostPasted), want: strings.Repeat("a", mostPasted)},
		"too long":       {text: strings.Repeat("a", mostPasted+1), fault: "terminal.paste.too_long"},
		"through ssh":    {remote: true, text: "hola", fault: "terminal.paste.remote"},
		"no program":     {none: true, fault: "terminal.paste.no_program"},
		"one that fails": {err: refused},
	} {
		got, err := fromClipboard(false, c.remote, func(bool) (string, bool, error) { return c.text, !c.none, c.err })
		var fault *words.Fault
		switch {
		case c.fault != "":
			if !errors.As(err, &fault) || fault.Key != c.fault || got != "" {
				t.Errorf("%s: err %v", name, err)
			}
		case got != c.want || !errors.Is(err, c.err):
			t.Errorf("%s: %d bytes, err %v", name, len(got), err)
		}
	}

	for said, empty := range map[string]bool{
		"Nothing is copied\n": true, "No selection\n": true,
		"Error: target UTF8_STRING not available\n": true, "Error: Can't open display: :9\n": false,
	} {
		if nothingCopied(said) != empty {
			t.Errorf("%q: empty %v", said, !empty)
		}
	}
}

func TestClipboard(t *testing.T) {
	refused := errors.New("refused")
	for name, c := range map[string]struct {
		remote, has bool
		asked       string
		err         error
	}{
		"the one of the system": {has: true, err: refused},
		"there is none":         {asked: "\x1b]52;c;aG9sYQ==\x07"},
		"through ssh":           {remote: true, has: true, asked: "\x1b]52;c;aG9sYQ==\x07"},
	} {
		var out strings.Builder
		err := toClipboard("hola", c.remote, func(string) (bool, error) { return c.has, refused }, &out)
		if out.String() != c.asked || !errors.Is(err, c.err) {
			t.Errorf("%s: asked %q, err %v", name, out.String(), err)
		}
	}
	var out strings.Builder
	if err := toClipboard(strings.Repeat("a", mostAsked), true, nil, &out); err == nil || out.Len() != 0 {
		t.Errorf("too long: asked %d bytes, err %v", out.Len(), err)
	}

	all := func(string) bool { return true }
	for _, c := range []struct {
		system, wayland, display, want string
	}{
		{"darwin", "", "", "pbcopy"},
		{"linux", "w", ":0", "wl-copy"},
		{"linux", "", ":0", "xclip -selection clipboard"},
		{"linux", "", "", ""},
	} {
		env := map[string]string{"WAYLAND_DISPLAY": c.wayland, "DISPLAY": c.display}
		got := clipboardCommand(c.system, func(k string) string { return env[k] }, all)
		if !slices.Equal(got, strings.Fields(c.want)) {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
