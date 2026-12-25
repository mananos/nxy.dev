//go:build windows

package platform

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
)

// scriptCmd runs a batch file with cmd.exe on a raw command line: quoted as for
// a program, a path or an argument with & or parentheses would be cut.
func scriptCmd(ctx context.Context, path string, args []string) *exec.Cmd {
	var line strings.Builder
	line.WriteString(`cmd.exe /d /s /c ""` + path + `"`)
	for _, a := range args {
		q := syscall.EscapeArg(a)
		if !strings.HasPrefix(q, `"`) && strings.ContainsAny(q, "&|<>^()") {
			q = `"` + q + `"`
		}
		line.WriteString(" " + q)
	}
	line.WriteString(`"`)
	c := exec.CommandContext(ctx, "cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: line.String()}
	return c
}
