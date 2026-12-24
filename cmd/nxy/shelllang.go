package main

import (
	"os"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shellLang is the language of the shell opened in dir: the first one set of
// what --lang asks for, shell.lang of the config and the language of the system,
// which is only asked for if the others say nothing.
func shellLang(asked, dir string, system func() string) string {
	if asked == "" {
		section, _ := platform.LoadConfig(dir, os.Getenv)["shell"].(map[string]any)
		asked, _ = section["lang"].(string)
	}
	if asked == "" {
		asked = system()
	}
	return words.Match(asked)
}
