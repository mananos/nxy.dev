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

// systemCopy gives text to the program of the clipboard, and reports false if
// there is none.
func systemCopy(text string) (bool, error) {
	command := clipboardCommand(runtime.GOOS, os.Getenv, func(name string) bool {
		_, err := exec.LookPath(name)
		return err == nil
	})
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
