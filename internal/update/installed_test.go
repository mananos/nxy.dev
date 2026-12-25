package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewest(t *testing.T) {
	bin := t.TempDir()
	put := func(v, file string) {
		d := filepath.Join(bin, v)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if file != "" {
			if err := os.WriteFile(filepath.Join(d, file), []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	put("2.2.2", "nxy.exe")
	put("2.3.0", "nxy.exe")
	put("2.10.0", "") // folder without binary: ignored
	put("9.0.0", "other.exe")
	put("junk", "nxy.exe")
	os.WriteFile(filepath.Join(bin, "nxy.cmd"), []byte("shim"), 0o644)

	put("9.1.0-beta.1", "nxy.exe") // a beta is never picked

	v, p := Newest(bin, "windows")
	if v != "2.3.0" || p != filepath.Join(bin, "2.3.0", "nxy.exe") {
		t.Fatalf("Newest = %q %q", v, p)
	}
	put("2.4.0-rc.1", "nxy.exe") // an rc still counts
	if v, _ := Newest(bin, "windows"); v != "2.4.0-rc.1" {
		t.Fatalf("Newest with an rc = %q", v)
	}
	if v, p := Newest(bin, "linux"); v != "" || p != "" {
		t.Fatalf("linux has no nxy without extension here: %q %q", v, p)
	}
	if v, _ := Newest(filepath.Join(bin, "nope"), "windows"); v != "" {
		t.Fatalf("missing dir: %q", v)
	}
}
