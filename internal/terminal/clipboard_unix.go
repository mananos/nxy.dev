//go:build linux || darwin

package terminal

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// copyWithin is the longest a program of the clipboard is waited for.
const copyWithin = 3 * time.Second

func found(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// head keeps what a program writes, up to a little more than mostPasted: what
// follows is taken and dropped.
type head struct{ kept []byte }

func (h *head) Write(p []byte) (int, error) {
	h.kept = append(h.kept, p[:min(len(p), mostPasted+1-len(h.kept))]...)
	return len(p), nil
}

// systemPaste reads the clipboard, or the selection, with the program there is
// for it, and reports false if there is none.
func systemPaste(selection bool) (string, bool, error) {
	command := pasteCommand(runtime.GOOS, os.Getenv, found, selection)
	if command == nil {
		return "", false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), copyWithin)
	defer cancel()
	var out head
	var said strings.Builder
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Stdout, cmd.Stderr = &out, &said
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if nothingCopied(said.String()) {
			return "", true, nil
		}
		return "", true, fmt.Errorf("%s: %w", command[0], err)
	}
	return string(out.kept), true, nil
}

// systemCopy gives text to the program of the clipboard, and reports false if
// there is none.
func systemCopy(text string) (bool, error) {
	command := clipboardCommand(runtime.GOOS, os.Getenv, found)
	if command == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), copyWithin)
	defer cancel()
	// its output is not taken: what stays serving the clipboard would hold it
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Stdin = strings.NewReader(text)
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return true, fmt.Errorf("%s: %w", command[0], err)
	}
	return true, nil
}
