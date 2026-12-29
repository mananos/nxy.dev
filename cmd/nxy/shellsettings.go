package main

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/configedit"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shellSettings is /config over the config of nxy, the one of nxy config, for
// the shell opened in dir. It only writes that of the person.
type shellSettings struct {
	dir string
	// shell is the folder of the installed shell, which keeps its channel; empty
	// if this one is not installed.
	shell string
}

// shellOptions are the fields of the config that /config can show.
var shellOptions = []string{"shell.sound", "shell.sound_done", "shell.sound_failed", "shell.sound_waiting",
	"shell.sound_after", "shell.context_notice", "shell.updates", "shell.animation", "shell.trim", "shell.web", "shell.lang", "shell.searcher"}

// List gives each with the value that rules. With a broken file of the person
// they come with the fault that says so.
func (c shellSettings) List() ([]shell.Setting, error) {
	userPath, repoPath, err := configFilePaths(c.dir)
	if err != nil {
		return nil, err
	}
	_, broken := userConfig(userPath)
	_, user := fileState(userPath)
	_, repo := fileState(repoPath)
	files := configedit.Files{User: user, Repo: repo}
	cfg := platform.LoadConfig(c.dir, os.Getenv)
	var out []shell.Setting
	for _, id := range shellOptions {
		field, ok := configedit.Lookup(id)
		if !ok {
			continue
		}
		o := shell.Setting{ID: id, Value: lookupPath(cfg, field.Path), Options: field.Options}
		switch configedit.SourcesOf(id, files, os.Getenv) {
		case configedit.SourceUser:
			o.Origin = shell.OwnSetting
		case configedit.SourceRepo:
			o.Origin = shell.ProjectSetting
		}
		if o.Value == nil { // without a factory value of its own, it is on
			o.Value = true
		}
		// the news are off if either of the two says so
		if id == "shell.updates" && lookupPath(user, field.Path) == false {
			o.Value, o.Origin = false, shell.OwnSetting
		}
		o.Bell = runtime.GOOS != "windows" && slices.Contains(field.Options, any("soft"))
		switch id {
		case "shell.lang": // the one that rules, also if it is that of the system
			o.Value = shellLang("", c.dir, func() string { return platform.SystemLanguage(os.Getenv) })
		case "shell.web":
			o.Yes = webAnswers().Allowed()
		case "shell.searcher":
			for _, s := range pi.SearcherChoices() {
				o.Choices = append(o.Choices, shell.Choice{Value: s.ID, Name: s.Name, Needs: s.Needs})
			}
		}
		out = append(out, o)
	}
	return append(out, c.others(userPath)...), broken
}

// others are the options that are not fields of nxy config, or not only that.
func (c shellSettings) others(userPath string) []shell.Setting {
	_, user := fileState(userPath)
	own := func(o shell.Setting, key string) shell.Setting {
		section, _ := user["shell"].(map[string]any)
		if _, ok := section[key]; ok {
			o.Origin = shell.OwnSetting
		}
		return o
	}
	model, effort := shellDefaults(userPath)
	var modes []any
	for _, m := range []chat.Mode{chat.ModeManual, chat.ModeDynamic, chat.ModeAuto, chat.ModeYolo} {
		modes = append(modes, string(m))
	}
	out := []shell.Setting{
		own(shell.Setting{ID: "shell.model", Value: model}, "model"),
		own(shell.Setting{ID: "shell.effort", Value: effort}, "effort"),
		own(shell.Setting{ID: "shell.mode", Value: string(savedMode(userPath)), Options: modes}, "mode"),
	}
	if installed, broken, _ := pi.WebState(); !installed {
		state := "missing"
		if broken {
			state = "broken"
		}
		out = append(out, shell.Setting{ID: "shell.search_install", Value: state})
	}
	if c.shell == "" {
		return out
	}
	if state, err := update.ReadState(c.shell); err == nil {
		o := shell.Setting{ID: "shell.channel", Value: cmp.Or(state.Channel, update.Stable), Options: []any{update.Stable, update.Beta}}
		// installing writes the stable one, which is not a choice of the person
		if state.Channel == update.Beta {
			o.Origin = shell.OwnSetting
		}
		out = append(out, o)
	}
	return out
}

// userConfig is the file of the person; a broken one is not to be written.
func userConfig(path string) (*platform.JSONDoc, error) {
	doc, _, err := platform.ReadJSONDoc(path)
	if err != nil {
		return nil, words.NewFault("shell.defaults.broken", "path", filepath.ToSlash(path))
	}
	return doc, nil
}

func (c shellSettings) Set(id string, value any) error {
	text, _ := value.(string)
	switch {
	case id == "shell.channel" && c.shell != "" && (text == update.Stable || text == update.Beta):
		_, err := update.Choose(c.shell, text, "")
		return err
	// these are not changed with nxy config set
	case (id == "shell.model" || id == "shell.effort") && text != "":
	case id == "shell.mode" && string(chat.ParseMode(text)) == text:
	default:
		if ok, reason := configedit.Validate(id, value); !ok || value == nil || !strings.HasPrefix(id, "shell.") {
			return words.NewFault("shell.config.invalid", "why", cmp.Or(reason, id))
		}
	}
	return c.write(func(doc *platform.JSONDoc) (bool, error) {
		return true, doc.Set(strings.Split(id, "."), value)
	})
}

// Reset takes it out of the file; without it there, nothing is written. A yes to
// search the web is taken back before anything else.
func (c shellSettings) Reset(id string) error {
	switch {
	case id == "shell.web" && webAnswers().Allowed():
		return webAnswers().Withdraw()
	case id == "shell.channel" && c.shell != "":
		_, err := update.Choose(c.shell, update.Stable, "")
		return err
	}
	return c.write(func(doc *platform.JSONDoc) (bool, error) {
		path := strings.Split(id, ".")
		had := doc.Has(path...)
		doc.Delete(path...)
		return had, nil
	})
}

func (c shellSettings) write(edit func(*platform.JSONDoc) (bool, error)) error {
	path, _, err := configFilePaths(c.dir)
	if err != nil {
		return err
	}
	return editUserConfig(path, edit)
}

// editUserConfig saves what edit does to the file of the person at path, keeping
// the rest. All that the shell saves there goes through here, one at a time,
// also between windows. A broken file is not touched.
func editUserConfig(path string, edit func(*platform.JSONDoc) (bool, error)) error {
	unlock, err := lockToSave(path)
	if err != nil {
		return err
	}
	defer unlock()
	doc, err := userConfig(path)
	if err != nil {
		return err
	}
	changed, err := edit(doc)
	if err != nil || !changed {
		return err
	}
	_, err = platform.WriteJSONDoc(path, doc)
	return err
}
