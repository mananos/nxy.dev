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

// pasteWithin is the longest a whole read of the clipboard is waited for: an
// image takes longer to come than a text.
const pasteWithin = 10 * time.Second

// head keeps what a program writes, up to a little more than most bytes: what
// follows is taken and dropped.
type head struct {
	most int
	kept []byte
}

func (h *head) Write(p []byte) (int, error) {
	h.kept = append(h.kept, p[:min(len(p), h.most+1-len(h.kept))]...)
	return len(p), nil
}

// systemPaste reads the clipboard, or the selection, with the program there is
// for it.
func systemPaste(selection bool) (string, []byte, error) {
	command := pasteCommand(runtime.GOOS, os.Getenv, found, selection)
	if command == nil {
		return "", nil, noProgram(runtime.GOOS, os.Getenv)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pasteWithin)
	defer cancel()
	return askClipboard(command, selection, func(command []string, most int) ([]byte, error) {
		out := head{most: most}
		var said strings.Builder
		cmd := exec.CommandContext(ctx, command[0], command[1:]...)
		cmd.Stdout, cmd.Stderr = &out, &said
		cmd.WaitDelay = time.Second
		if err := cmd.Run(); err != nil {
			if nothingCopied(said.String()) {
				return nil, nil
			}
			return nil, fmt.Errorf("%s: %w", command[0], err)
		}
		return out.kept, nil
	})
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
