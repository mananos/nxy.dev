package shell

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// views are what the shell opens in a window over the conversation and takes its
// own keys; nil if not open.
type views struct {
	remembering *remembering // the view of the memory
	configuring *configuring // that of /config
}

// closeViews goes back to the conversation from either of them.
func (s *shell) closeViews() {
	s.closeMemory()
	s.closeSettings()
}

// configuring is the view of /config while it is open.
type configuring struct {
	view   *render.Settings // what is drawn, filled from the rest
	all    []Setting
	models []chat.ModelInfo // nil until they are read
	names  *modelNames      // what the providers are called
	used   string           // the model of the conversation
	shown  []Setting        // those of the rows of the view, in their order
	search input.Box
	saving bool // a change is under way: another one waits for it
}

// settingRow is an option that /config shows, by its id, which is also the key
// of its name, and the key of its note.
type settingRow struct{ id, note string }

// settingGroups are the options of /config, in the order they are shown.
var settingGroups = []struct {
	name string
	rows []settingRow
}{
	{"shell.config.new_chats", []settingRow{{"shell.model", ""}, {"shell.effort", "shell.config.next_chat"},
		{"shell.lang", "shell.config.next_opening"}}},
	{"shell.config.sound", []settingRow{{"shell.sound", ""}, {"shell.sound_done", "shell.config.test"},
		{"shell.sound_failed", "shell.config.test"}, {"shell.sound_waiting", "shell.config.test"}, {"shell.sound_after", ""}}},
	{"shell.config.notices", []settingRow{{"shell.context_notice", "shell.config.before_summing"},
		{"shell.updates", "shell.config.next_opening"}}},
	{"shell.config.permissions", []settingRow{{"shell.mode", "shell.config.mode"}}},
	{"shell.config.web", []settingRow{{"shell.web", "shell.config.next_opening"}, {"shell.searcher", ""},
		{searchRow, "shell.config.install"}}},
	{"shell.config.spend", []settingRow{{"shell.trim", "shell.config.next_command"}}},
	{"shell.config.screen", []settingRow{{"shell.animation", ""}}},
	{"shell.config.update", []settingRow{{"shell.channel", ""}}},
}

// searchRow is the option that installs the search of the web, and searchAddon
// what Supply knows it by.
const searchRow, searchAddon = "shell.search_install", "web-access"

var toneNames = map[any]string{"soft": "shell.config.tone.soft", "low": "shell.config.tone.low", "double": "shell.config.tone.double"}

// valueNames are the values that the catalog names, by the option that takes them.
var valueNames = map[string]map[any]string{
	"shell.sound_done":    toneNames,
	"shell.sound_failed":  toneNames,
	"shell.sound_waiting": toneNames,
	"shell.lang":          {"es": "shell.config.lang.es", "en": "shell.config.lang.en"},
	"shell.model":         {"": "shell.config.model_unset"},
	"shell.effort":        {"": "shell.config.effort_unset"},
	"shell.searcher":      {"auto": "shell.config.auto"},
	"shell.channel":       {"stable": "shell.config.stable", "beta": "shell.config.beta"},
	searchRow:             {"missing": "shell.config.missing", "broken": "shell.config.incomplete"},
}

// valueSaid is the value of an option as it is seen.
func valueSaid(w *words.Words, o Setting) string {
	if c, ok := choiceOf(o); ok {
		return c.Name
	}
	switch v := o.Value.(type) {
	case bool:
		if v {
			return w.Say("shell.config.yes")
		}
		return w.Say("shell.config.no")
	case string:
		if key, ok := valueNames[o.ID][v]; ok {
			return w.Say(key)
		}
		if o.ID == "shell.mode" {
			return render.ModeName(w, chat.Mode(v))
		}
	case float64:
		switch {
		case o.ID == "shell.sound_after":
			return w.Say("shell.config.seconds", "n", int(v))
		case o.ID == "shell.context_notice" && v == 0:
			return w.Say("shell.config.no")
		case o.ID == "shell.context_notice":
			return w.Say("shell.config.percent", "n", int(v))
		}
	}
	return fmt.Sprint(o.Value)
}

// choiceOf is the one the value of o is called by.
func choiceOf(o Setting) (Choice, bool) {
	i := slices.IndexFunc(o.Choices, func(c Choice) bool { return c.Value == o.Value })
	if i < 0 {
		return Choice{}, false
	}
	return o.Choices[i], true
}

// noteOf is what is said beside an option: note, or what its value asks to say.
func noteOf(w *words.Words, o Setting, note string) string {
	switch o.ID {
	case "shell.model":
		next := w.Say("shell.config.next_chat")
		if c, ok := choiceOf(o); ok {
			return c.Group + " · " + next
		}
		return next
	case "shell.mode":
		if o.Value == string(chat.ModeAuto) {
			return w.Say("shell.config.mode_auto")
		}
	case "shell.web":
		if o.Yes {
			return w.Say("shell.config.withdraw")
		}
	case "shell.searcher":
		if o.Value == "auto" {
			return w.Say("shell.config.falls_back")
		}
		return w.Say("shell.config.fixed")
	case "shell.channel":
		if o.Value == "beta" {
			return w.Say("shell.config.or_stable")
		}
		return w.Say("shell.config.or_beta")
	}
	if note == "" {
		return ""
	}
	return w.Say(note)
}

// seen is the row of an option.
func seen(w *words.Words, o Setting, note string) render.SettingRow {
	r := render.SettingRow{Name: w.Say(o.ID), Value: valueSaid(w, o), Note: noteOf(w, o, note)}
	switch {
	case o.ID == searchRow: // it is nobody's: it is something to do
	case o.Origin == OwnSetting:
		r.Origin, r.Own = w.Say("shell.config.own"), true
	case o.Origin == ProjectSetting:
		r.Origin, r.Note = w.Say("shell.config.project"), w.Say("shell.config.project_note")
	default:
		r.Origin = w.Say("shell.config.factory")
	}
	return r
}

// complete gives an option of the model what only the engine knows: the models,
// and the levels that the one of new chats takes.
func (c *configuring) complete(o Setting) Setting {
	switch o.ID {
	case "shell.model":
		names := shortNames(c.models)
		for _, m := range c.models {
			value := m.Provider + "/" + m.ID
			o.Options = append(o.Options, value)
			o.Choices = append(o.Choices, Choice{Value: value, Name: names[value], Group: c.names.group(m.Provider)})
		}
	case "shell.effort":
		model := c.used
		if i := slices.IndexFunc(c.all, func(o Setting) bool { return o.ID == "shell.model" }); i >= 0 && c.all[i].Value != "" {
			model = fmt.Sprint(c.all[i].Value)
		}
		for _, level := range c.levels(model) {
			o.Options = append(o.Options, level)
		}
	}
	return o
}

// levels are those the model takes, none if it is not known.
func (c *configuring) levels(model string) []string {
	i := slices.IndexFunc(c.models, func(m chat.ModelInfo) bool { return m.Provider+"/"+m.ID == model })
	if i < 0 {
		return nil
	}
	return c.models[i].Efforts
}

// refresh fills what is drawn with what matches the search.
func (c *configuring) refresh() {
	v, said := c.view, c.view.Words
	v.Query = c.search.Text()
	_, v.Cursor = c.search.Shown()
	sought := strings.Fields(render.Folded(v.Query))
	v.Groups, v.All, c.shown = nil, nil, nil
	for _, g := range settingGroups {
		all := render.SettingGroup{Name: said.Say(g.name)}
		var matched []render.SettingRow
		for _, row := range g.rows {
			i := slices.IndexFunc(c.all, func(o Setting) bool { return o.ID == row.id })
			if i < 0 {
				continue
			}
			o := c.complete(c.all[i])
			if o.Bell {
				all.About = said.Say("shell.config.bell")
			}
			r := seen(said, o, row.note)
			all.Rows = append(all.Rows, r)
			text := render.Folded(strings.Join([]string{all.Name, r.Name, r.Value, r.Note}, " "))
			if !slices.ContainsFunc(sought, func(w string) bool { return !strings.Contains(text, w) }) {
				matched = append(matched, r)
				c.shown = append(c.shown, o)
			}
		}
		if len(all.Rows) > 0 {
			v.All = append(v.All, all)
		}
		if len(matched) > 0 {
			v.Groups = append(v.Groups, render.SettingGroup{Name: all.Name, About: all.About, Rows: matched})
		}
	}
	v.Selected = max(min(v.Selected, len(c.shown)-1), 0)
}

// take takes what was read of the options, and why they cannot be changed.
func (c *configuring) take(all []Setting, err error) {
	said := c.view.Words
	c.view.Loading, c.view.Warning = false, ""
	if err != nil {
		var fault *words.Fault
		if errors.As(err, &fault) {
			c.view.Warning = said.Error(err)
		} else {
			c.view.Warning = said.Say("shell.config.unread", "cause", err)
		}
	}
	c.all = all
	c.refresh()
}

// chosen is the option the arrows are on.
func (c *configuring) chosen() (Setting, bool) {
	if c.view.Selected >= len(c.shown) {
		return Setting{}, false
	}
	return c.shown[c.view.Selected], true
}

// configure opens the view of /config, searching arg if there is one.
func (s *shell) configure(arg string) {
	if s.Settings == nil {
		s.say(s.Words.Say("shell.config.none"))
		return
	}
	c := &configuring{view: &render.Settings{Words: s.Words, NoColor: s.NoColor, Loading: true}, names: &s.names, used: s.chat.Model}
	c.search.Replace(arg)
	c.refresh()
	s.configuring, s.pane, s.list.on = c, c.view, false
	store := s.Settings
	s.aside(func(_ context.Context, back comeBack) {
		all, err := store.List()
		back(drawn(func(s *shell) { c.take(all, err) }))
	})
	// apart from the options, which do not wait for the engine
	engine := s.Chat
	s.aside(func(_ context.Context, back comeBack) {
		models, err := engine.Models()
		if err != nil {
			return // the rows of the model stay as they are saved
		}
		models = slices.Clone(models)
		slices.SortStableFunc(models, func(a, b chat.ModelInfo) int { return cmp.Compare(a.Provider, b.Provider) })
		back(drawn(func(s *shell) {
			c.models = models
			c.refresh()
		}))
	})
}

// settingUp reports whether the view of /config is the one seen.
func (s *shell) settingUp() bool {
	return s.configuring != nil && s.pane == render.Pane(s.configuring.view)
}

// closeSettings goes back to the conversation.
func (s *shell) closeSettings() {
	if s.settingUp() {
		s.pane = nil
	}
	s.configuring = nil
}

// change saves apart what write does to the option id, and puts it to work once
// it is saved, also if the view was closed meanwhile.
func (s *shell) change(c *configuring, id string, write func(Settings) error) {
	if c.saving {
		return
	}
	c.saving = true
	store := s.Settings
	s.aside(func(_ context.Context, back comeBack) {
		refused := write(store)
		all, err := store.List()
		back(drawn(func(s *shell) { s.stored(c, id, all, err, refused) }))
	})
}

// stored takes what came of a change.
func (s *shell) stored(c *configuring, id string, all []Setting, err, refused error) {
	c.saving = false
	var fault *words.Fault
	switch {
	case errors.As(refused, &fault):
		s.warn(s.Words.Error(refused))
	case refused != nil:
		s.warn(s.Words.Say("shell.config.unsaved", "cause", refused))
	default:
		if i := slices.IndexFunc(all, func(o Setting) bool { return o.ID == id }); i >= 0 {
			s.apply(all[i])
		}
	}
	c.take(all, err)
}

// apply puts to work at once what an option of the sounds, of the notices or of
// the animation says. The rest count from the next opening.
func (s *shell) apply(o Setting) {
	on, name := o.Value != false, fmt.Sprint(o.Value)
	n, _ := o.Value.(float64)
	switch o.ID {
	case "shell.sound":
		s.Alerts.Mute = !on
	case "shell.sound_done":
		s.Alerts.Done = name
	case "shell.sound_failed":
		s.Alerts.Failed = name
	case "shell.sound_waiting":
		s.Alerts.Waiting = name
	case "shell.sound_after":
		s.Alerts.Away = time.Duration(n * float64(time.Second))
	case "shell.context_notice":
		s.Alerts.AlmostFull = int(n)
	case "shell.animation":
		s.NoAnimation = !on
	case "shell.mode":
		if name == string(chat.ModeAuto) {
			s.say(s.Words.Say("shell.mode.auto.cost"))
		}
	}
}

// settingsKey gives a key to the view of /config, which takes them before the
// conversation and the box. It reports false if it is not open.
func (s *shell) settingsKey(k input.Key) bool {
	if !s.settingUp() || s.asks.current != nil {
		return false
	}
	if s.menuView() != nil { // a list that came on its own takes the keys
		s.closeSettings()
		return false
	}
	switch k.Kind {
	case input.MouseDrag, input.MouseRelease:
		return false
	}
	callOff(&s.leaving)
	c := s.configuring
	switch k.Kind {
	case input.Esc, input.CtrlC:
		if c.search.Text() == "" {
			s.closeSettings()
			return true
		}
		c.search.Replace("")
		c.view.Selected = 0
		c.refresh()
	case input.Up, input.WheelUp, input.PageUp:
		c.view.Selected = max(c.view.Selected-1, 0)
	case input.Down, input.WheelDown, input.PageDown:
		c.view.Selected = max(min(c.view.Selected+1, len(c.shown)-1), 0)
	case input.Left:
		s.step(c, -1)
	case input.Right:
		s.step(c, 1)
	case input.Delete:
		if o, ok := c.chosen(); ok && (o.Origin != FactorySetting || o.Yes) {
			s.change(c, o.ID, func(store Settings) error {
				// without its model, the effort would be that of another one
				if err := store.Reset(o.ID); err != nil || o.ID != "shell.model" {
					return err
				}
				return store.Reset("shell.effort")
			})
		}
	case input.Enter:
		s.openSetting(c)
	default:
		c.write(k)
	}
	return true
}

// step changes the chosen option to the one by places from its value.
func (s *shell) step(c *configuring, by int) {
	o, ok := c.chosen()
	if !ok || len(o.Options) == 0 {
		return
	}
	i := slices.Index(o.Options, o.Value)
	if i < 0 && by < 0 {
		i = 0 // the last one comes before what is none of them
	}
	s.save(c, o.ID, o.Options[(i+by+len(o.Options))%len(o.Options)])
}

// save saves the value of the option id. The effort saved goes with a model that
// does not take it.
func (s *shell) save(c *configuring, id string, value any) {
	var effort any
	var levels []string
	if i := slices.IndexFunc(c.all, func(o Setting) bool { return o.ID == "shell.effort" }); i >= 0 && id == "shell.model" {
		effort, levels = c.all[i].Value, c.levels(fmt.Sprint(value))
	}
	s.change(c, id, func(store Settings) error {
		if err := store.Set(id, value); err != nil {
			return err
		}
		if e, _ := effort.(string); e != "" && !slices.Contains(levels, e) {
			return store.Reset("shell.effort")
		}
		return nil
	})
}

// openSetting does what Enter does on the chosen option.
func (s *shell) openSetting(c *configuring) {
	o, ok := c.chosen()
	if !ok {
		return
	}
	switch o.ID {
	case "shell.model":
		s.listSetting(c, o, "shell.menu.model", "shell.menu.search.model")
	case "shell.searcher":
		s.listSetting(c, o, "shell.menu.searcher", "shell.menu.search.searcher")
	case "shell.mode":
		s.listModes(c, o)
	case searchRow:
		s.installSearch()
	default:
		s.try(c)
	}
}

// listSetting opens the values of o in a list that is searched.
func (s *shell) listSetting(c *configuring, o Setting, title, search string) {
	if len(o.Options) == 0 {
		s.say(s.Words.Say("shell.menu.loading"))
		return
	}
	needs := map[string]string{"key": "shell.config.needs_key", "account": "shell.config.needs_account", "server": "shell.config.needs_server"}
	var options []option
	for _, value := range o.Options {
		of := o
		of.Value = value
		entry := render.MenuEntry{Text: valueSaid(s.Words, of), Current: value == o.Value}
		choice, _ := choiceOf(of)
		entry.Group = choice.Group
		if key := needs[choice.Needs]; key != "" {
			entry.About = s.Words.Say(key)
		}
		options = append(options, option{entry: entry, value: fmt.Sprint(value)})
	}
	s.listOver(c, &picker{kind: render.MenuModel, title: s.Words.Say(title), search: s.Words.Say(search), options: options})
}

// listModes opens the modes, with what each does, to choose that of new chats.
func (s *shell) listModes(c *configuring, o Setting) {
	var options []option
	for _, m := range s.modeOptions() {
		m.entry.Current = m.value == o.Value
		options = append(options, option{entry: m.entry, value: m.value})
	}
	s.listOver(c, &picker{kind: render.MenuMode, title: s.Words.Say("shell.menu.mode"), options: options})
}

// listOver shows p in place of the view of /config, which is back once it is
// closed. What is chosen in it is saved in the chosen option.
func (s *shell) listOver(c *configuring, p *picker) {
	o, ok := c.chosen()
	if !ok {
		return
	}
	back := func(s *shell) {
		if s.configuring == c {
			s.pane = c.view
		}
	}
	for i := range p.options {
		value := p.options[i].value
		p.options[i].then = func(s *shell) {
			back(s)
			s.save(c, o.ID, value)
		}
	}
	p.closed, p.help = back, s.Words.Say("shell.config.keys_list")
	p.current()
	s.pane = nil
	s.menu.show(p)
}

// installSearch asks whether to install the search of the web, with the screen
// that asks it of what a provider is missing.
func (s *shell) installSearch() {
	if s.busy() { // /config stays open
		s.say(s.Words.Say("shell.config.install_busy"))
		return
	}
	s.closeSettings()
	s.supply(chat.Provider{ID: searchAddon, Name: "pi-web-access", Install: true})
}

// searchInstalled takes how the install of the search ended: an idle engine is
// launched again, to take it.
func (s *shell) searchInstalled(err error) {
	if err != nil {
		s.note("error", s.Words.Say("shell.web.failed", "why", s.Words.Error(err)))
		return
	}
	if s.busy() || s.feed.switching {
		s.note("note", s.Words.Say("shell.config.search_installed_later"))
		return
	}
	done := s.Words.Say("shell.config.search_installed")
	reload := s.reload()
	s.changing++
	s.apart(func() change {
		err := reload()
		return change{err: err, then: func(s *shell) { s.note("note", done) }}
	})
}

// try sounds the tone of the chosen option, also with the sounds off.
func (s *shell) try(c *configuring) {
	o, ok := c.chosen()
	if tone, is := o.Value.(string); ok && is && strings.HasPrefix(o.ID, "shell.sound_") && toneNames[tone] != "" {
		s.Screen.Chime(tone)
	}
}

// write takes a key of what is searched.
func (c *configuring) write(k input.Key) {
	before := c.search.Text()
	switch k.Kind {
	case input.Rune, input.Paste:
		c.search.Handle(input.Key{Kind: input.Paste, Text: strings.ReplaceAll(k.Text, "\n", " ")})
	case input.Backspace, input.WordBackspace, input.KillToStart:
		c.search.Handle(k)
	}
	if c.search.Text() != before {
		c.view.Selected = 0
	}
	c.refresh()
}
