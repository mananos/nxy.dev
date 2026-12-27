package pi

import (
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/filter"
)

// Looking at a path of the network connects to its host: telling the harm of a
// command does not do it, also when the chat is in a folder of the network. The
// disk is not looked at here.
func TestHarmLooksAtNoNetworkPath(t *testing.T) {
	before := statPath
	t.Cleanup(func() { statPath = before })
	statPath = func(path string) (os.FileInfo, error) {
		if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
			t.Errorf("looked at %q", path)
		}
		return nil, fs.ErrNotExist
	}
	for _, path := range []string{`\\host\share\f`, "//host/share/f"} {
		if found, folder := onDisk(path); !found || folder {
			t.Errorf("onDisk(%q) = %v, %v, want a file that exists", path, found, folder)
		}
	}
	if got := filter.Harm("echo x > nuevo", `\\host\share`, onDisk); got != filter.Overwrites {
		t.Errorf("in a folder of the network: %q, want %q", got, filter.Overwrites)
	}
	// elsewhere two slashes are one, and the path is of this machine
	if runtime.GOOS == "windows" {
		if got := filter.Harm("echo x > //host/share/f", t.TempDir(), onDisk); got != filter.Overwrites {
			t.Errorf("to a path of the network: %q, want %q", got, filter.Overwrites)
		}
	}
}
