package main

import (
	"path/filepath"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shell.model and shell.effort are what new chats start with. They are read and
// written only in the config of the user, at path: a repo does not choose them.

// shellDefaults are the ones saved, empty without them.
func shellDefaults(path string) (model, effort string) {
	doc, _, err := platform.ReadJSONDoc(path)
	if err != nil {
		return "", ""
	}
	saved := func(key string) string {
		v, _ := doc.Get("shell", key)
		s, _ := v.(string)
		return s
	}
	return saved("model"), saved("effort")
}

// keepShellDefaults saves both at once. Without an effort none stays saved, which
// would be that of another model. A broken config is not touched.
func keepShellDefaults(path, model, effort string) error {
	doc, _, err := platform.ReadJSONDoc(path)
	if err != nil {
		return words.NewFault("shell.defaults.broken", "path", filepath.ToSlash(path))
	}
	if err := doc.Set([]string{"shell", "model"}, model); err != nil {
		return err
	}
	if effort == "" {
		doc.Delete("shell", "effort")
	} else if err := doc.Set([]string{"shell", "effort"}, effort); err != nil {
		return err
	}
	_, err = platform.WriteJSONDoc(path, doc)
	return err
}
