package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestShellPictures(t *testing.T) {
	// a viewer that keeps what it is given to open
	viewer := func(t *testing.T, system string, env map[string]string) (*shellPictures, *[]string) {
		t.Helper()
		opened := &[]string{}
		p := newShellPictures()
		p.temp, p.system = t.TempDir(), system
		p.env = func(name string) string { return env[name] }
		p.found = func(string) bool { return true }
		p.open = func(path string) error { *opened = append(*opened, path); return nil }
		return p, opened
	}
	picture := func(kind, name, data string) chat.Image {
		return chat.Image{Picture: chat.Picture{Name: name}, Type: kind, Data: []byte(data)}
	}
	screen := map[string]string{"DISPLAY": ":0"}
	faulted := func(t *testing.T, err error, key string) *words.Fault {
		t.Helper()
		var fault *words.Fault
		if !errors.As(err, &fault) || fault.Key != key {
			t.Fatalf("got %v, want %s", err, key)
		}
		for _, lang := range []string{"es", "en"} {
			if said := words.New(lang).Error(err); said == "" || said == key {
				t.Errorf("%s: nothing is said of %s", lang, key)
			}
		}
		return fault
	}

	t.Run("it opens the bytes, with the extension of its type", func(t *testing.T) {
		p, opened := viewer(t, "windows", nil)
		for _, c := range []struct{ kind, name, ext string }{
			{"image/png", "foto.exe", ".png"}, // the name is not believed
			{"image/jpeg", "a.bat", ".jpg"},
			{"image/gif", "", ".gif"},
			{"image/webp", `..\..\x.cmd`, ".webp"},
		} {
			if err := p.OpenImage(picture(c.kind, c.name, c.kind)); err != nil {
				t.Fatal(err)
			}
			path := (*opened)[len(*opened)-1]
			if filepath.Ext(path) != c.ext || filepath.Dir(filepath.Dir(path)) != p.temp {
				t.Errorf("%s: opened %s", c.kind, path)
			}
			if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, []byte(c.kind)) {
				t.Errorf("%s: holds %q, %v", c.kind, data, err)
			}
		}
		if err := p.OpenImage(picture("text/html", "x.png", "x")); err == nil || len(*opened) != 4 {
			t.Errorf("opened what is no image: %v", err)
		}
	})

	t.Run("closing removes the folder, and nothing is opened after", func(t *testing.T) {
		p, opened := viewer(t, "linux", screen)
		if err := p.OpenImage(picture("image/png", "", "x")); err != nil {
			t.Fatal(err)
		}
		p.Close()
		if left, err := os.ReadDir(p.temp); err != nil || len(left) != 0 {
			t.Errorf("left %v, %v", left, err)
		}
		if err := p.OpenImage(picture("image/png", "", "x")); err == nil || len(*opened) != 1 {
			t.Errorf("opened after closing: %v", err)
		}
	})

	t.Run("through ssh or without a screen it is not opened", func(t *testing.T) {
		for key, c := range map[string]struct {
			system string
			env    map[string]string
		}{
			"shell.image.remote":     {"windows", map[string]string{"SSH_CONNECTION": "x"}},
			"shell.image.no_display": {"linux", nil},
		} {
			p, opened := viewer(t, c.system, c.env)
			faulted(t, p.OpenImage(picture("image/png", "", "x")), key)
			if left, _ := os.ReadDir(p.temp); len(*opened) != 0 || len(left) != 0 {
				t.Errorf("%s: opened %v, wrote %v", key, *opened, left)
			}
		}
		p, _ := viewer(t, "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"})
		if err := p.OpenImage(picture("image/png", "", "x")); err != nil {
			t.Errorf("on Wayland: %v", err)
		}
	})

	t.Run("a missing program is named", func(t *testing.T) {
		p, _ := viewer(t, "linux", screen)
		p.found = func(string) bool { return false }
		fault := faulted(t, p.OpenImage(picture("image/png", "", "x")), "shell.image.no_program")
		if said := words.New("es").Error(fault); !bytes.Contains([]byte(said), []byte("xdg-open")) {
			t.Errorf("said %q", said)
		}
	})

	t.Run("a viewer that fails is told", func(t *testing.T) {
		p, _ := viewer(t, "windows", nil)
		p.open = func(string) error { return errors.New("se rompió") }
		faulted(t, p.OpenImage(picture("image/png", "", "x")), "shell.image.unopened")
	})

	t.Run("the first time, its folders of more than a day are removed", func(t *testing.T) {
		p, _ := viewer(t, "windows", nil)
		folder := func(name string, age time.Duration) string {
			path := filepath.Join(p.temp, name)
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			at := time.Now().Add(-age)
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
			return path
		}
		old := folder(shellPicturesPrefix+"old", 25*time.Hour)
		recent := folder(shellPicturesPrefix+"recent", time.Hour)
		other := folder("other", 48*time.Hour)
		if err := p.OpenImage(picture("image/png", "", "x")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Errorf("the old one is still there: %v", err)
		}
		for _, path := range []string{recent, other} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("removed %s: %v", path, err)
			}
		}
	})
}
