package terminal

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// Git Bash without ConPTY gives the programs a named pipe instead of a console.
func TestTerminalMintty(t *testing.T) {
	for name, want := range map[string]bool{
		"msys-1888ae32e00d56aa-pty0-from-master":  true,
		"cygwin-e022582115c10879-pty12-to-master": true,
		"msys-1888ae32e00d56aa-pipe-nt-0x6":       false,
		"other-pty0-from-master":                  false,
	} {
		path, err := windows.UTF16PtrFromString(fmt.Sprintf(`\\.\pipe\%s`, name))
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.CreateNamedPipe(path, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE, 1, 512, 512, 0, nil)
		if err != nil {
			t.Skip(err) // a terminal that is open has that name
		}
		f := os.NewFile(uintptr(h), name)
		if got := Is(f); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
		f.Close()
	}
}
