package update

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDaily(t *testing.T) {
	day := time.Date(2026, 12, 24, 9, 0, 0, 0, time.Local)
	asked, down := 0, false
	source := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		asked++
		if down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		io.WriteString(w, listed) // stable 3.0.0, beta 3.1.0-beta.1
	})
	dir := t.TempDir()
	ask := func(inUse string, now time.Time, want string, requests int) {
		t.Helper()
		if got := source.News(context.Background(), dir, inUse, now); got != want || asked != requests {
			t.Errorf("News(%s, %s) = %q after %d requests, want %q after %d", inUse, now.Format(time.DateTime), got, asked, want, requests)
		}
	}

	// twice the same day is one request, and what was found is told without it
	ask("2.9.1", day, "3.0.0", 1)
	ask("2.9.1", day.Add(10*time.Hour), "3.0.0", 1)
	ask("3.0.0", day, "", 1) // nothing higher than the one in use
	ask("3.0.1", day, "", 1)
	// another day, another; also if the clock went back
	ask("2.9.1", day.AddDate(0, 0, 1), "3.0.0", 2)
	ask("2.9.1", day.AddDate(0, 0, -5), "3.0.0", 3)
	ask("2.9.1", day.AddDate(0, 0, -5), "3.0.0", 3)

	// without network it keeps what was found, and the try counts
	down = true
	ask("2.9.1", day.AddDate(0, 0, 2), "3.0.0", 4)
	ask("2.9.1", day.AddDate(0, 0, 2), "3.0.0", 4)
	dir = t.TempDir()
	ask("2.9.1", day, "", 5)
	down = false
	ask("2.9.1", day, "", 5)

	// what was found for another channel is not told, and the day still counts
	dir = t.TempDir()
	ask("2.9.1", day, "3.0.0", 6)
	if _, err := Choose(dir, Beta, ""); err != nil {
		t.Fatal(err)
	}
	ask("2.9.1", day, "", 6)
	ask("2.9.1", day.AddDate(0, 0, 1), "3.1.0-beta.1", 7)

	// a broken file is as if there were none, and is written again
	path := filepath.Join(dir, "news.json")
	if err := os.WriteFile(path, []byte(`{"day":`), 0o644); err != nil {
		t.Fatal(err)
	}
	ask("2.9.1", day, "3.1.0-beta.1", 8)
	ask("2.9.1", day, "3.1.0-beta.1", 8)

	// if the try cannot be noted, nothing is asked
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	ask("2.9.1", day, "", 8)
}
