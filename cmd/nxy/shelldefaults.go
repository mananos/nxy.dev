package main

import (
	"path/filepath"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shell.model, shell.effort and shell.mode are what new chats start with. They
// are kept only in the config of the user, at path: a repo does not choose them.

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

// savedMode is the one saved; without one, or with one that is none, Manual.
func savedMode(path string) chat.Mode {
	doc, _, err := platform.ReadJSONDoc(path)
	if err != nil {
		return chat.ModeManual
	}
	v, _ := doc.Get("shell", "mode")
	s, _ := v.(string)
	return chat.ParseMode(s)
}

// keepShellMode saves the mode. A broken config is not touched.
func keepShellMode(path string, mode chat.Mode) error {
	doc, _, err := platform.ReadJSONDoc(path)
	if err != nil {
		return words.NewFault("shell.defaults.broken", "path", filepath.ToSlash(path))
	}
	if err := doc.Set([]string{"shell", "mode"}, string(mode)); err != nil {
		return err
	}
	_, err = platform.WriteJSONDoc(path, doc)
	return err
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
