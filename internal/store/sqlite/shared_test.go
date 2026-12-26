package sqlite

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/memory"
	nxyversion "github.com/mananos/nxy.dev/v2/internal/version"
)

// sharedBase builds a closed database with the first n migrations.
func sharedBase(t *testing.T, n int) string {
	t.Helper()
	migs, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	path := dbPath(t)
	s, err := openWith(ctx, path, time.Now, migs[:n])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func schemaVersionOf(t *testing.T, path string) int {
	t.Helper()
	r, ok, err := OpenReadOnly(ctx, path)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	defer r.Close()
	v, err := currentVersion(ctx, r.db)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A migration added without saying since which nxy it exists would leave the
// shell believing an older plugin can still open its database.
func TestFormatSince(t *testing.T) {
	migs, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if latest := migs[len(migs)-1].version; latest != formatSchema {
		t.Errorf("the last migration is %d and FormatSince (%s) is of %d: update both in shared.go", latest, FormatSince, formatSchema)
	}
	if !nxyversion.Stable(FormatSince) || nxyversion.Compare(FormatSince, nxyversion.Version) > 0 {
		t.Errorf("FormatSince = %q, want a final version up to %s", FormatSince, nxyversion.Version)
	}
}

func TestOpenShared(t *testing.T) {
	migs, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	latest := migs[len(migs)-1].version

	untouched := func(t *testing.T, path string, want error) {
		t.Helper()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s, err := OpenShared(ctx, path, time.Now)
		if !errors.Is(err, want) || s != nil {
			t.Fatalf("got %v %v, want %v", s, err, want)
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
	}

	t.Run("newer", func(t *testing.T) {
		path := sharedBase(t, len(migs))
		s, err := Open(ctx, path, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO schema_version (version) VALUES (?)`, latest+1); err != nil {
			t.Fatal(err)
		}
		s.Close()
		untouched(t, path, ErrSchemaNewer)
	})

	t.Run("older than 16", func(t *testing.T) {
		untouched(t, sharedBase(t, 15), ErrSchemaOlder)
	})

	t.Run("schema 16", func(t *testing.T) {
		path := sharedBase(t, 16)
		s, err := OpenShared(ctx, path, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if s.machineID == "" {
			t.Error("no machine id")
		}
		if _, err := s.AddRule(ctx, rule("r", "open the base once", "q")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddGlobalRule(ctx, rule("", "always test", "q")); err != nil {
			t.Fatal(err)
		}
		l, err := s.AddLearning(ctx, memory.Learning{Repo: "r", Text: "Tests need TZ set."})
		if err != nil {
			t.Fatal(err)
		}
		if rs, err := s.Rules(ctx, "r"); err != nil || len(rs) != 1 {
			t.Fatal(rs, err)
		}
		if rs, err := s.GlobalRules(ctx); err != nil || len(rs) != 1 {
			t.Fatal(rs, err)
		}
		if ls, err := s.Learnings(ctx, "r"); err != nil || len(ls) != 1 {
			t.Fatal(ls, err)
		}
		if err := s.CountDeliveries(ctx, []string{l.ID}); err != nil {
			t.Fatal(err)
		}
		if hits, err := s.Search(ctx, "r", false, "TZ", 0); err != nil || len(hits) != 1 {
			t.Fatal(hits, err)
		}
		if _, err := s.DeleteMemory(ctx, l.Short); err != nil {
			t.Fatal(err)
		}
		if ls, err := s.Learnings(ctx, "r"); err != nil || len(ls) != 0 {
			t.Fatal(ls, err)
		}
		if v := schemaVersionOf(t, path); v != 16 {
			t.Errorf("version %d, want 16", v)
		}
		if _, err := os.Stat(path + ".bak"); !errors.Is(err, os.ErrNotExist) {
			t.Error("a .bak appeared", err)
		}
	})

	// the plugin may be creating the file right now: with no table yet there is nothing to migrate
	t.Run("empty file", func(t *testing.T) {
		path := dbPath(t)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := OpenShared(ctx, path, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if v := schemaVersionOf(t, path); v != latest {
			t.Errorf("version %d, want %d", v, latest)
		}
	})

	t.Run("tables without a version", func(t *testing.T) {
		path := dbPath(t)
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE other (x)`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		untouched(t, path, ErrSchemaOlder)
	})

	t.Run("created by both at once", func(t *testing.T) {
		for range 10 {
			path := dbPath(t)
			start := make(chan struct{})
			errs := make(chan error, 8)
			for i := range 8 {
				open := OpenShared
				if i%2 == 1 {
					open = Open
				}
				go func() {
					<-start
					s, err := open(ctx, path, time.Now)
					if err == nil {
						err = s.Close()
					}
					errs <- err
				}()
			}
			close(start)
			for range 8 {
				if err := <-errs; err != nil {
					t.Error(err)
				}
			}
			if t.Failed() {
				return
			}
		}
	})

	t.Run("missing", func(t *testing.T) {
		path := dbPath(t)
		s, err := OpenShared(ctx, path, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if v := schemaVersionOf(t, path); v != latest {
			t.Errorf("version %d, want %d", v, latest)
		}
	})
}
