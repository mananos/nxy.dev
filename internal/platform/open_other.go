//go:build !windows

package platform

import (
	"fmt"
	"os/exec"
	"runtime"
	"time"
)

// openerFails is how long the opener is given to say that it could not open.
const openerFails = 2 * time.Second

func hideWindow(*exec.Cmd) {}

func openPath(path string) error {
	argv := openCommand(runtime.GOOS, path)
	c := exec.Command(argv[0], argv[1:]...)
	if err := c.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }() // reaps the child
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("%s: %w", argv[0], err)
		}
	case <-time.After(openerFails): // it stays as long as the program it opened
	}
	return nil
}
