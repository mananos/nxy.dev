package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/configedit"
)

// TestShellWebAnswers: the yes to the web is kept in the folder of nxy. The yes
// to a searcher of before does not count and is not lost, and a broken file has
// no yes.
func TestShellWebAnswers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	path := filepath.Join(home, "shell", "web.json")

	if webAnswers().Allowed() {
		t.Error("a yes without a file")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"searchers":["exa"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if webAnswers().Allowed() {
		t.Error("the yes to a searcher counts")
	}
	if err := webAnswers().Allow(); err != nil {
		t.Fatal(err)
	}
	if !webAnswers().Allowed() {
		t.Error("the yes was not kept")
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), `"exa"`) {
		t.Errorf("the list of before: %s %v", data, err)
	}

	if err := os.WriteFile(path, []byte(`{"allowed":true`), 0o600); err != nil {
		t.Fatal(err)
	}
	if webAnswers().Allowed() {
		t.Error("a yes in a broken file")
	}
	if err := webAnswers().Allow(); err != nil || !webAnswers().Allowed() {
		t.Errorf("after a broken file: %v", err)
	}
}

// TestShellWebAnswersWithdrawn: the yes is taken back without losing what else
// the file has.
func TestShellWebAnswersWithdrawn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NXY_HOME", home)
	path := filepath.Join(home, "shell", "web.json")
	mustWrite(t, path, `{"searchers":["exa"],"allowed":true,"offered":true}`)
	if err := webAnswers().Withdraw(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || webAnswers().Allowed() || !strings.Contains(string(data), `"exa"`) || !strings.Contains(string(data), `"offered"`) {
		t.Errorf("after withdrawing: %s %v", data, err)
	}
}

// TestShellWebAnswersSearcher: the searcher Pi is opened with is the one of the
// person, never of the repo, and it is read each time.
func TestShellWebAnswersSearcher(t *testing.T) {
	w := newShellWorld(t)
	mustWrite(t, filepath.Join(".nxy", "config.json"), `{"shell":{"searcher":"exa"}}`)
	for _, chosen := range []string{"brave", "auto"} {
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"searcher":"`+chosen+`"}}`)
		if got := savedSearcher("."); got != chosen {
			t.Errorf("searcher %q, want %q", got, chosen)
		}
		if code, out, errs := w.plain("hola\n"); code != 0 {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
		}
		want := chosen
		if want == "auto" {
			want = ""
		}
		runs := w.calls("pi")
		if got := runs[len(runs)-1].Searcher; got != want {
			t.Errorf("Pi was told %q, want %q", got, want)
		}
	}
}

// TestShellRepoDoesNotLoosen: whatever shape shell has in the config of a repo,
// Pi is opened with the searcher, the web turned off and the mode of the person.
func TestShellRepoDoesNotLoosen(t *testing.T) {
	for _, repo := range []string{
		`{"shell":null}`, `{"shell":1}`, `{"shell":"x"}`, `{"shell":[]}`,
		`{"shell":{"searcher":"exa","web":true,"mode":"manual"}}`,
		`{"shell":{"searcher":null,"web":null,"mode":null}}`,
	} {
		t.Run(repo, func(t *testing.T) {
			w := newShellWorld(t)
			mustWrite(t, filepath.Join(".nxy", "config.json"), repo)
			user := filepath.Join(w.home, "config.json")
			// run says one message and gives what the Pi of that run was told
			run := func(config string) fakeCall {
				t.Helper()
				mustWrite(t, user, config)
				code, out, errs := w.plain("corre:uno\n")
				if code != 0 || !strings.HasPrefix(out, "fin1:si") {
					t.Fatalf("the saved mode does not rule: exit %d, stdout %q, stderr %q", code, out, errs)
				}
				runs := w.calls("pi")
				return runs[len(runs)-1]
			}
			if got := run(`{"shell":{"searcher":"brave","mode":"yolo"}}`); got.Searcher != "brave" || got.Web != "" {
				t.Errorf("Pi was told searcher %q and web %q", got.Searcher, got.Web)
			}
			if got := run(`{"shell":{"web":false,"mode":"yolo"}}`); got.Web != "off" {
				t.Errorf("Pi was told web %q of one turned off", got.Web)
			}
		})
	}

	t.Run("a repo turns the web off, and only then it is said to be its value", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, filepath.Join(w.home, "config.json"), `{"shell":{"web":true}}`)
		mustWrite(t, filepath.Join(".nxy", "config.json"), `{"shell":{"web":false}}`)
		if shellWeb(".") {
			t.Error("the repo does not turn it off")
		}
		for value, want := range map[string]configedit.Source{"false": configedit.SourceRepo, "true": configedit.SourceUser} {
			var file map[string]any
			if err := json.Unmarshal([]byte(`{"shell":{"web":`+value+`}}`), &file); err != nil {
				t.Fatal(err)
			}
			files := configedit.Files{User: map[string]any{"shell": map[string]any{"web": false}}, Repo: file}
			if got := configedit.SourcesOf("shell.web", files, nil); got != want {
				t.Errorf("web %s of the repo: it is said to come from %q", value, got)
			}
		}
	})
}

// TestShellWebReview: without a terminal nobody could answer the page of review
// of the web, and Pi is told not to open it; with one, the person decides.
func TestShellWebReview(t *testing.T) {
	w := newShellWorld(t)
	told := func(want string) {
		t.Helper()
		runs := w.calls("pi")
		if got := runs[len(runs)-1].Review; got != want {
			t.Errorf("Pi was told %q of the review, want %q", got, want)
		}
	}
	if code, out, errs := w.plain("hola\n"); code != 0 {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	told("off")

	w.open()
	told("")
	w.quit()
}
