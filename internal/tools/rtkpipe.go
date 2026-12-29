package tools

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
)

// pipeTimeout bounds `rtk pipe`; the tests shorten it.
var pipeTimeout = 5 * time.Second

// RtkPipe cuts an output already made with `rtk pipe -f name`, given by its
// input and without a shell. False on a failure to run, a timeout, a non-zero
// exit or no answer: it is as if rtk were not there.
func RtkPipe(rtkPath, name, output string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), pipeTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, rtkPath, "pipe", "-f", name)
	hideWindow(c)
	c.WaitDelay = time.Second
	c.Stdin = strings.NewReader(output)
	var stdout bytes.Buffer
	c.Stdout = &stdout
	if c.Run() != nil {
		return "", false
	}
	got := strings.TrimRight(stdout.String(), "\r\n")
	return got, got != ""
}
