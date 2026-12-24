package terminal

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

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
