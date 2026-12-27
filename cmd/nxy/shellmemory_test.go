package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/memory"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
)

// pluginMemory saves a rule of the repo, a global one and a learning, as the
// plugin does, and returns the path of the database.
func pluginMemory(t *testing.T, w *shellWorld) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(w.home, "nxy.db")
	s, err := sqlite.Open(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repo := platform.RepoKey(dir)
	rule := memory.Rule{Repo: repo, Text: "los montos van en centavos", Question: "montos?", Origin: memory.OriginChat}
	if _, err := s.AddRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	global := memory.Rule{Text: "los nombres van en ingles", Question: "nombres?", Origin: memory.OriginChat}
	if _, err := s.AddGlobalRule(ctx, global); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddLearning(ctx, memory.Learning{Repo: repo, Text: "la cola se vacia sola"}); err != nil {
		t.Fatal(err)
	}
	return path
}

// briefs is the starting text each Pi was given.
func briefs(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, c := range piCalls(t) {
		out = append(out, c.Brief)
	}
	return out
}

// piCalls are the runs of the fake Pi.
func piCalls(t *testing.T) []fakeCall {
	t.Helper()
	b, err := os.ReadFile(fakeStore(fakeCallsFile))
	if err != nil {
		t.Fatal(err)
	}
	var out []fakeCall
	for dec := json.NewDecoder(bytes.NewReader(b)); dec.More(); {
		var c fakeCall
		if err := dec.Decode(&c); err != nil {
			t.Fatal(err)
		}
		if c.Program == "pi" {
			out = append(out, c)
		}
	}
	return out
}

var saved = []string{"los montos van en centavos", "los nombres van en ingles", "la cola se vacia sola"}

func TestShellMemory(t *testing.T) {
	t.Run("a new chat and a resumed one know what the plugin saved", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, installedPiSession(), "")
		pluginMemory(t, w)
		for _, args := range [][]string{nil, {"--continue"}} {
			code, out, errs := w.plain("hola\n", args...)
			if code != 0 || out != "eco:hola\n" || strings.Contains(errs, "memoria") {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
			}
		}
		for _, c := range piCalls(t) {
			if !strings.Contains(c.Tools, "nxy_learn") {
				t.Errorf("Pi was given the tools %q", c.Tools)
			}
		}
		got := briefs(t)
		if len(got) != 2 || got[0] != got[1] {
			t.Fatalf("Pi was given %q", got)
		}
		for _, want := range saved {
			if !strings.Contains(got[0], want) {
				t.Errorf("%q is not in %q", want, got[0])
			}
		}
	})

	for _, c := range []struct{ name, change, want string }{
		{"a newer database", `INSERT INTO schema_version (version) VALUES (999)`,
			"La memoria tiene un formato más nuevo. Actualizá la shell para seguir usándola: nxy update"},
		{"an older database", `DELETE FROM schema_version WHERE version >= 16`, "plugin de Claude Code"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newShellWorld(t)
			path := pluginMemory(t, w)
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.Exec(c.change)
			if err := errors.Join(err, db.Close()); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			code, out, errs := w.plain("hola\n")
			if code != 0 || out != "eco:hola\n" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errs)
			}
			if n := strings.Count(errs, c.want); n != 1 {
				t.Errorf("%q is said %d times in %q", c.want, n, errs)
			}
			got := briefs(t)
			if len(got) != 1 || got[0] == "" || strings.Contains(got[0], saved[0]) {
				t.Errorf("Pi was given %q", got)
			}
			if tools := piCalls(t)[0].Tools; strings.Contains(tools, "nxy_learn") {
				t.Errorf("Pi was given the tools %q", tools)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Error("the database changed")
			}
			if _, err := os.Stat(path + ".bak"); !errors.Is(err, os.ErrNotExist) {
				t.Error("a .bak appeared", err)
			}
		})
	}

	t.Run("the tools save in the repo of the folder, with paths from its root", func(t *testing.T) {
		w := newShellWorld(t)
		path := pluginMemory(t, w)
		root, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "sub")
		for _, d := range []string{filepath.Join(root, ".git"), dir} {
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		m := toolMemory(shellMemory(dir), dir)
		if m == nil {
			t.Fatal("no memory for the tools")
		}
		ctx := context.Background()
		learnt, err := m.Learn(ctx, "se prueba desde sub", []string{"a.go"})
		if err != nil {
			t.Fatal(err)
		}
		s, err := sqlite.Open(ctx, path, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		got, err := s.Learnings(ctx, platform.RepoKey(root))
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(got, func(l memory.Learning) bool { return l.ID == learnt.ID })
		if i < 0 || !slices.Equal(got[i].Files, []string{"sub/a.go"}) {
			t.Errorf("saved %+v", got)
		}
	})

	// the saved text is repeated, and the memory that cannot be used is said all
	// the same, on the screen
	t.Run("a chat resumed once the database is newer", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, installedPiSession(), "")
		path := pluginMemory(t, w)
		if code, _, errs := w.plain("hola\n"); code != 0 {
			t.Fatalf("exit %d, %q", code, errs)
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(`INSERT INTO schema_version (version) VALUES (999)`)
		if err := errors.Join(err, db.Close()); err != nil {
			t.Fatal(err)
		}
		w.start("--continue")
		w.expect("formato más nuevo")
		w.quit()
	})

	// the database becomes newer with the shell open: only the change of chat
	// can say it
	t.Run("a chat changed to once the database is newer", func(t *testing.T) {
		w := newShellWorld(t)
		mustWrite(t, installedPiSession(), "")
		path := pluginMemory(t, w)
		if code, _, errs := w.plain("primera\n"); code != 0 {
			t.Fatalf("exit %d, %q", code, errs)
		}
		w.open()
		const notice = "La memoria tiene un"
		if strings.Contains(w.s.Shown(), notice) {
			t.Fatalf("said before the database changed: %q", w.s.Shown())
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(`INSERT INTO schema_version (version) VALUES (999)`)
		if err := errors.Join(err, db.Close()); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		w.send("/sessions primera\r")
		w.expect("Elegí")
		time.Sleep(time.Second)
		w.send("\r")
		w.showing("eco:primera", notice)
		w.send("segunda\r")
		w.showing("eco:segunda")
		if n := strings.Count(w.s.Shown(), notice); n != 1 {
			t.Errorf("the notice is %d times in %q", n, w.s.Shown())
		}
		w.quit()
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Error("the database changed")
		}
	})
}
