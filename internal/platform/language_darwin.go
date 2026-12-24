package platform

import (
	"context"
	"os/exec"
	"time"
)

func systemLanguage(getenv func(string) string) string {
	return macLanguage(getenv, func() string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/defaults", "read", "-g", "AppleLanguages").Output()
		if err != nil {
			return ""
		}
		return string(out)
	})
}
