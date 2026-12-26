package terminal

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/picture"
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
		remote      bool
		text        string
		err         error
		want, fault string
	}{
		"the text":       {text: "hola", want: "hola"},
		"the longest":    {text: strings.Repeat("a", mostPasted), want: strings.Repeat("a", mostPasted)},
		"too long":       {text: strings.Repeat("a", mostPasted+1), fault: "terminal.paste.too_long"},
		"through ssh":    {remote: true, text: "hola", fault: "terminal.paste.remote"},
		"one that fails": {err: refused},
	} {
		got, _, err := fromClipboard(false, c.remote, func(bool) (string, []byte, error) { return c.text, nil, c.err })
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

// TestPasteImage: a text goes before an image, which type of image is asked for,
// which program is missing on each session and which terminal keeps Ctrl+V. With
// NXY_CLIPBOARD_REAL=1 the clipboard of the person is read; else not touched.
func TestPasteImage(t *testing.T) {
	const (
		wl       = "wl-paste --no-newline --type text"
		wlTypes  = "wl-paste --list-types"
		x        = "xclip -selection clipboard -o"
		xTargets = "xclip -selection clipboard -t TARGETS -o"
	)
	for name, c := range map[string]struct {
		command, types string
		selection      bool
		asked          []string
	}{
		"text before image": {command: wl, types: "image/png\ntext/plain;charset=utf-8\n", asked: []string{wlTypes, wl}},
		"the best image": {command: wl, types: "text/html\nimage/jpeg\nimage/png\n",
			asked: []string{wlTypes, "wl-paste --no-newline --type image/png"}},
		"text of x11": {command: x, types: "TARGETS\nUTF8_STRING\nimage/png\n", asked: []string{xTargets, x}},
		"image of x11": {command: x, types: "TARGETS\nimage/bmp\nimage/jpeg\n",
			asked: []string{xTargets, "xclip -selection clipboard -t image/jpeg -o"}},
		"no image":       {command: x, types: "TARGETS\ntext/html\n", asked: []string{xTargets, x}},
		"nothing copied": {command: wl, asked: []string{wlTypes, wl}},
		"the selection":  {command: wl + " --primary", selection: true, asked: []string{wl + " --primary"}},
		"mac":            {command: "pbpaste", asked: []string{"pbpaste"}},
	} {
		var asked []string
		text, image, err := askClipboard(strings.Fields(c.command), c.selection, func(command []string, most int) ([]byte, error) {
			line := strings.Join(command, " ")
			asked = append(asked, line)
			if line == wlTypes || line == xTargets {
				return []byte(c.types), nil
			}
			if want := map[bool]int{false: mostPasted, true: mostPastedImage}[strings.Contains(line, "image/")]; most != want {
				t.Errorf("%s: %q keeps %d", name, line, most)
			}
			return []byte("read"), nil
		})
		wantText, wantImage := "read", ""
		if strings.Contains(c.asked[len(c.asked)-1], "image/") {
			wantText, wantImage = "", "read"
		}
		if !slices.Equal(asked, c.asked) || text != wantText || string(image) != wantImage || err != nil {
			t.Errorf("%s: asked %q, text %q, image %q, err %v", name, asked, text, image, err)
		}
	}
	refused := errors.New("refused")
	if _, _, err := askClipboard(strings.Fields(wl), false, func([]string, int) ([]byte, error) { return nil, refused }); !errors.Is(err, refused) {
		t.Errorf("one that fails: %v", err)
	}

	for name, c := range map[string]struct {
		size  int
		fault string
	}{
		"an image":     {size: 8},
		"one too big":  {size: mostPastedImage + 1, fault: "terminal.paste.image_too_big"},
		"over of text": {size: mostPasted + 1},
	} {
		_, image, err := fromClipboard(false, false, func(bool) (string, []byte, error) { return "", make([]byte, c.size), nil })
		var fault *words.Fault
		switch {
		case c.fault != "":
			if !errors.As(err, &fault) || fault.Key != c.fault || image != nil {
				t.Errorf("%s: err %v", name, err)
			}
		case len(image) != c.size || err != nil:
			t.Errorf("%s: %d bytes, err %v", name, len(image), err)
		}
	}

	for _, c := range []struct {
		system, wayland, display, key, program string
	}{
		{"linux", "w", ":0", "terminal.paste.missing", "wl-clipboard"},
		{"linux", "", ":0", "terminal.paste.missing", "xclip"},
		{"linux", "", "", "terminal.paste.no_program", ""},
		{"darwin", "", "", "terminal.paste.no_program", ""},
	} {
		env := map[string]string{"WAYLAND_DISPLAY": c.wayland, "DISPLAY": c.display}
		missing := noProgram(c.system, func(k string) string { return env[k] })
		_, _, err := fromClipboard(false, false, func(bool) (string, []byte, error) { return "", nil, missing })
		var fault *words.Fault
		if !errors.As(err, &fault) || fault.Key != c.key {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		for _, lang := range []string{"es", "en"} {
			said := words.New(lang).Error(err)
			if c.program != "" && (!strings.Contains(said, c.program) || !strings.Contains(said, "@")) {
				t.Errorf("%+v in %s: %q", c, lang, said)
			}
		}
	}

	for session, keeps := range map[string]bool{"": false, "0f1e": true} {
		t.Setenv("WT_SESSION", session)
		if got := new(Terminal).TakesCtrlV(); got != keeps {
			t.Errorf("WT_SESSION %q: keeps Ctrl+V %v", session, got)
		}
	}

	if os.Getenv("NXY_CLIPBOARD_REAL") == "1" {
		text, image, err := systemPaste(false)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("the clipboard: %d bytes of text, %d of image, starting %q", len(text), len(image), image[:min(len(image), 8)])
	}

	// the CI puts the picture of that file in the clipboard of its machine
	if path := os.Getenv("NXY_CLIPBOARD_IMAGE"); path != "" {
		file, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want, err := picture.Fit(file)
		if err != nil {
			t.Fatal(err)
		}
		text, image, err := systemPaste(false)
		if err != nil || text != "" {
			t.Fatalf("text %q, err %v", text, err)
		}
		if got, err := picture.Fit(image); err != nil || got.Width != want.Width || got.Height != want.Height {
			t.Errorf("the clipboard: %d bytes, %d x %d, err %v; want %d x %d", len(image), got.Width, got.Height, err, want.Width, want.Height)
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
