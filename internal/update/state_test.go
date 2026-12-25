package update

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shell")
	file := filepath.Join(dir, "state")
	written := func(want string) {
		t.Helper()
		if b, err := os.ReadFile(file); err != nil || string(b) != want {
			t.Errorf("state: %q, %v; want %q", b, err, want)
		}
	}

	if s, err := ReadState(dir); err != nil || s.Current != "" || s.Previous != "" || s.Channel != "" {
		t.Errorf("nothing installed: %+v, %v", s, err)
	}
	_, err := Back(dir)
	said(t, "nothing installed", err, "update.back")

	put(t, binaryIn(dir, "3.0.0"), "a")
	if _, err := Choose(dir, Stable, "3.0.0"); err != nil {
		t.Fatal(err)
	}
	_, err = Back(dir)
	said(t, "only one", err, "update.back")
	written("channel=stable\ncurrent=3.0.0\n")

	// The one in use is broken: going back does not look at it.
	put(t, binaryIn(dir, "3.0.1"), "not a program")
	if _, err := Choose(dir, Beta, "3.0.1"); err != nil {
		t.Fatal(err)
	}
	written("channel=beta\ncurrent=3.0.1\nprevious=3.0.0\n")
	if _, err := Choose(dir, "", "3.0.1"); err != nil {
		t.Fatal(err)
	}
	written("channel=beta\ncurrent=3.0.1\nprevious=3.0.0\n")
	if _, err := Choose(dir, Stable, ""); err != nil {
		t.Fatal(err)
	}
	written("channel=stable\ncurrent=3.0.1\nprevious=3.0.0\n")

	if s, err := Back(dir); err != nil || s.Current != "3.0.0" || s.Previous != "3.0.1" {
		t.Errorf("back: %+v, %v", s, err)
	}
	if s, err := Back(dir); err != nil || s.Current != "3.0.1" || s.Previous != "3.0.0" {
		t.Errorf("back twice: %+v, %v", s, err)
	}

	if err := os.RemoveAll(filepath.Join(dir, "3.0.0")); err != nil {
		t.Fatal(err)
	}
	_, err = Back(dir)
	said(t, "previous deleted", err, "update.back")
	written("channel=stable\ncurrent=3.0.1\nprevious=3.0.0\n")

	// A version that is gone does not take the place of the previous one.
	put(t, binaryIn(dir, "3.0.0"), "a")
	if err := os.RemoveAll(filepath.Join(dir, "3.0.1")); err != nil {
		t.Fatal(err)
	}
	if s, err := Choose(dir, "", "3.0.2"); err != nil || s.Current != "3.0.2" || s.Previous != "3.0.0" {
		t.Errorf("current gone: %+v, %v", s, err)
	}

	put(t, file, "\x00garbage\ncurrent=../../x\nprevious=\nchannel=nightly\n=\n")
	if s, err := ReadState(dir); err != nil || s.Current != "" || s.Previous != "" || s.Channel != "" {
		t.Errorf("broken: %+v, %v", s, err)
	}
	_, err = Back(dir)
	said(t, "broken", err, "update.back")

	put(t, binaryIn(dir, "3.0.1"), "b")
	put(t, file, "later=yes\r\ncurrent=3.0.1\r\nprevious=3.0.0\r\n")
	if _, err := Back(dir); err != nil {
		t.Fatal(err)
	}
	written("current=3.0.0\nprevious=3.0.1\nlater=yes\n")

	windows := runtime.GOOS == "windows"
	if got, ok := At(binaryIn(dir, "3.0.0")); !ok || got != dir {
		t.Errorf("installed: %q, %v", got, ok)
	}
	elsewhere := filepath.Join(filepath.Dir(dir), "bin")
	put(t, filepath.Join(elsewhere, "state"), "")
	for _, exe := range []string{
		binaryIn(elsewhere, "3.0.0"),                        // the plugin's
		binaryIn(filepath.Join(dir, "x", "shell"), "3.0.0"), // no state
		filepath.Join(dir, "bin", exeName(runtime.GOOS)),
		filepath.Join(dir, "3.0.0", "other"),
	} {
		if got, ok := At(exe); ok || got != "" {
			t.Errorf("%s (windows %v): %q", exe, windows, got)
		}
	}
}
