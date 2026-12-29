package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestShellSettings: /config is over the same configuration as nxy config: it
// says whose each value is, keeps the rest of the file and leaves a broken one.
func TestShellSettings(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	user := filepath.Join(home, "config.json")
	store := shellSettings{dir: repo}
	of := func(id string) shell.Setting {
		t.Helper()
		all, err := store.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("no %s", id)
		return shell.Setting{}
	}
	is := func(id string, value any, origin shell.SettingOrigin) {
		t.Helper()
		if s := of(id); s.Value != value || s.Origin != origin || len(s.Options) == 0 {
			t.Errorf("%s: %+v, want %v of %v", id, s, value, origin)
		}
	}
	read := func() string {
		data, err := os.ReadFile(user)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	is("shell.sound", true, shell.FactorySetting)
	is("shell.sound_done", "soft", shell.FactorySetting)
	is("shell.sound_after", 10.0, shell.FactorySetting)
	is("shell.context_notice", 80.0, shell.FactorySetting)
	is("shell.animation", true, shell.FactorySetting)
	is("shell.updates", true, shell.FactorySetting)
	// nxy config show says the sound is on, and of the factory
	if code, out, _ := runCmd(t, "", "config", "show", "--cwd", t.TempDir()); code != 0 || !regexp.MustCompile(`shell\.sound +true`).MatchString(out) {
		t.Errorf("config show: %d %s", code, out)
	}

	if err := store.Reset("shell.sound"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(user); err == nil {
		t.Error("going back to the factory made a file")
	}

	// the trimming is on, and what is turned off counts from the next output
	trims := func(want bool, origin shell.SettingOrigin) {
		t.Helper()
		is("shell.trim", want, origin)
		if shellTrim(repo) != want {
			t.Errorf("shellTrim: want %v", want)
		}
	}
	trims(true, shell.FactorySetting)
	if err := store.Set("shell.trim", false); err != nil {
		t.Fatal(err)
	}
	trims(false, shell.OwnSetting)
	if err := store.Reset("shell.trim"); err != nil {
		t.Fatal(err)
	}
	trims(true, shell.FactorySetting)

	mustWrite(t, user, `{"other":{"a":1},"shell":{"lang":"es"}}`)
	if err := store.Set("shell.sound_after", 30.0); err != nil {
		t.Fatal(err)
	}
	if err := store.Set("shell.sound", false); err != nil {
		t.Fatal(err)
	}
	is("shell.sound_after", 30.0, shell.OwnSetting)
	is("shell.sound", false, shell.OwnSetting)
	if data := read(); !strings.Contains(data, `"a": 1`) || !strings.Contains(data, `"lang": "es"`) || !strings.Contains(data, `"sound_after": 30`) {
		t.Errorf("the file: %s", data)
	}
	if code, out, _ := runCmd(t, "", "config", "show", "--cwd", repo); code != 0 || !strings.Contains(out, "shell.sound_after") || !strings.Contains(out, "30") {
		t.Errorf("config show: %d %s", code, out)
	}
	if err := store.Set("shell.sound_done", "loud"); err == nil {
		t.Error("a value that is none was saved")
	}
	if err := store.Reset("shell.sound_after"); err != nil {
		t.Fatal(err)
	}
	is("shell.sound_after", 10.0, shell.FactorySetting)

	project := filepath.Join(repo, ".nxy", "config.json")
	mustWrite(t, project, `{"shell":{"sound_done":"double","updates":true}}`)
	if err := store.Set("shell.sound_done", "low"); err != nil {
		t.Fatal(err)
	}
	is("shell.sound_done", "double", shell.ProjectSetting)
	// either of the two turns the news off
	if err := store.Set("shell.updates", false); err != nil {
		t.Fatal(err)
	}
	is("shell.updates", false, shell.OwnSetting)

	// the ones of the new chats and of the web, that only the person chooses
	for id, value := range map[string]any{"shell.model": "anthropic/opus", "shell.effort": "high",
		"shell.mode": "auto", "shell.searcher": "brave", "shell.web": false} {
		if err := store.Set(id, value); err != nil {
			t.Fatal(id, err)
		}
		if s := of(id); s.Value != value || s.Origin != shell.OwnSetting {
			t.Errorf("%s: %+v", id, s)
		}
		if err := store.Reset(id); err != nil {
			t.Fatal(id, err)
		}
		if s := of(id); s.Origin != shell.FactorySetting {
			t.Errorf("%s after Reset: %+v", id, s)
		}
	}
	if s := of("shell.searcher"); s.Value != "auto" || len(s.Choices) < 2 {
		t.Errorf("searcher: %+v", s)
	}
	if err := store.Set("shell.mode", "turbo"); err == nil {
		t.Error("a mode that is none was saved")
	}
	// the yes to search is taken back first
	answers := webAnswers()
	if err := answers.Allow(); err != nil {
		t.Fatal(err)
	}
	if s := of("shell.web"); !s.Yes {
		t.Errorf("web: %+v", s)
	}
	if err := store.Reset("shell.web"); err != nil {
		t.Fatal(err)
	}
	if of("shell.web").Yes || answers.Allowed() {
		t.Error("the yes is still there")
	}
	// saved at the same time, none is lost
	var saving sync.WaitGroup
	for _, save := range []func() error{
		func() error { return store.Set("shell.sound", false) },
		func() error { return store.Set("shell.animation", false) },
		func() error { return store.Set("shell.sound_done", "low") },
		func() error { return store.Set("shell.context_notice", 90.0) },
		func() error { return keepShellMode(user, chat.ModeYolo) },
		func() error { return keepShellDefaults(user, "anthropic/opus", "low") },
	} {
		saving.Add(1)
		go func() {
			defer saving.Done()
			if err := save(); err != nil {
				t.Error(err)
			}
		}()
	}
	saving.Wait()
	for _, want := range []string{`"sound": false`, `"animation": false`, `"sound_done": "low"`, `"context_notice": 90`,
		`"mode": "yolo"`, `"model": "anthropic/opus"`, `"effort": "low"`, `"a": 1`} {
		if !strings.Contains(read(), want) {
			t.Errorf("lost %s: %s", want, read())
		}
	}

	broken := `{"shell":`
	mustWrite(t, user, broken)
	if all, err := store.List(); err == nil || len(all) == 0 {
		t.Errorf("a broken file: %d settings, %v", len(all), err)
	}
	if err := store.Set("shell.sound", true); err == nil {
		t.Error("written over a broken file")
	}
	if err := store.Reset("shell.sound"); err == nil {
		t.Error("reset in a broken file")
	}
	if err := keepShellMode(user, chat.ModeYolo); err == nil {
		t.Error("the mode was written over a broken file")
	}
	if read() != broken {
		t.Errorf("the broken file was touched: %s", read())
	}
}

func TestShellAlerts(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	for _, c := range []struct {
		saved string
		want  shell.Alerts
	}{
		{`{"sound":false,"sound_done":"double","sound_failed":"soft","sound_waiting":"low","sound_after":30,"context_notice":90}`,
			shell.Alerts{Mute: true, Away: 30 * time.Second, Done: "double", Failed: "soft", Waiting: "low", AlmostFull: 90}},
		// 0 turns the notice off: it is one of its values
		{`{"context_notice":0}`,
			shell.Alerts{Away: 10 * time.Second, Done: "soft", Failed: "low", Waiting: "double"}},
		{`{"sound_done":"loud","sound_failed":3,"sound_waiting":"","sound_after":7,"context_notice":"full"}`,
			shell.Alerts{Away: 10 * time.Second, Done: "soft", Failed: "low", Waiting: "double", AlmostFull: 80}},
	} {
		mustWrite(t, filepath.Join(home, "config.json"), `{"shell":`+c.saved+`}`)
		if got := shellAlerts(dir); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.saved, got, c.want)
		}
	}
}
