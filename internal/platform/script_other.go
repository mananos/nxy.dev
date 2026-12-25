//go:build !windows

package platform

import (
	"context"
	"os/exec"
)

// scriptCmd runs a script with sh, which asks for no exec bit.
func scriptCmd(ctx context.Context, path string, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", append([]string{path}, args...)...)
}
