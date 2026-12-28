package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPluginNews(t *testing.T) {
	day := time.Date(2026, 12, 24, 9, 0, 0, 0, time.Local)
	asked, down := 0, false
	var published []string
	source := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		asked++
		if down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var list []string
		for _, v := range published {
			list = append(list, fmt.Sprintf(`{"tag_name":"v%s","assets":[{"name":"nxy_%s_linux_amd64","browser_download_url":"https://x/b"}]}`, v, v))
		}
		io.WriteString(w, "["+strings.Join(list, ",")+"]")
	})
	dir := t.TempDir()
	ask := func(plugin, needed string, now time.Time, want string, requests int) {
		t.Helper()
		if got := source.PluginNews(context.Background(), dir, plugin, needed, now); got != want || asked != requests {
			t.Errorf("PluginNews(%s, %s, %s) = %q after %d requests, want %q after %d", plugin, needed, now.Format(time.DateTime), got, asked, want, requests)
		}
	}

	// it solves it, even if it brings no shell; told only once
	published = []string{"2.9.0", "2.10.0-beta.1"}
	ask("2.8.0", "2.9.0", day, "2.9.0", 1)
	ask("2.8.0", "2.9.0", day, "", 1)
	ask("2.8.0", "2.9.0", day.AddDate(0, 0, 1), "", 2)
	// another one comes out
	published = []string{"2.9.0", "3.0.0"}
	ask("2.8.0", "2.9.0", day.AddDate(0, 0, 2), "3.0.0", 3)
	ask("2.8.0", "2.9.0", day.AddDate(0, 0, 2), "", 3)

	// nothing to say: up to date, or what is published does not reach, or only a beta does
	dir = t.TempDir()
	ask("3.0.0", "2.9.0", day, "", 4)
	ask("2.9.0", "2.9.0", day, "", 4)
	ask("2.8.0", "3.1.0", day, "", 4)
	ask("unknown", "2.9.0", day, "", 4)
	dir, published = t.TempDir(), []string{"2.8.0", "2.9.0-beta.1"}
	ask("2.8.0", "2.9.0", day, "", 5)

	// without network nothing, and the try counts
	dir, down = t.TempDir(), true
	ask("2.8.0", "2.9.0", day, "", 6)
	down, published = false, []string{"2.9.0"}
	ask("2.8.0", "2.9.0", day, "", 6)

	// a file of an earlier nxy does not say the last stable: tomorrow it is asked
	dir = t.TempDir()
	path := filepath.Join(dir, "news.json")
	if err := os.WriteFile(path, []byte(`{"day":"2026-12-24","channel":"stable","version":"3.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ask("2.8.0", "2.9.0", day, "", 6)
	ask("2.8.0", "2.9.0", day.AddDate(0, 0, 1), "2.9.0", 7)

	// one request a day for both, in either order, and neither forgets the other
	dir, published = t.TempDir(), []string{"2.9.0", "3.0.0"}
	news := func(now time.Time, want string, requests int) {
		t.Helper()
		if got := source.News(context.Background(), dir, "2.9.1", now); got != want || asked != requests {
			t.Errorf("News(%s) = %q after %d requests, want %q after %d", now.Format(time.DateTime), got, asked, want, requests)
		}
	}
	news(day, "3.0.0", 8)
	ask("2.8.0", "2.9.0", day, "3.0.0", 8)
	news(day, "3.0.0", 8)
	ask("2.8.0", "2.9.0", day, "", 8)
	ask("2.8.0", "2.9.0", day.AddDate(0, 0, 1), "", 9)
	news(day.AddDate(0, 0, 1), "3.0.0", 9)

	// if it cannot be noted as told, it is not told
	dir = t.TempDir()
	news(day, "3.0.0", 10)
	blocked := filepath.Join(dir, "news.json")
	b, err := os.ReadFile(blocked)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if os.WriteFile(filepath.Join(dir, "probe"), b, 0o600) != nil { // only where permissions hold
		ask("2.8.0", "2.9.0", day, "", 10)
	}
}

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

// TestFound: what was found before is told without asking, nor writing.
func TestFound(t *testing.T) {
	dir := t.TempDir()
	if got := Found(dir); got != "" {
		t.Errorf("with nothing noted: %q", got)
	}
	path := filepath.Join(dir, "news.json")
	noted := `{"day":"2026-12-01","channel":"stable","version":"3.0.0"}`
	if err := os.WriteFile(path, []byte(noted), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Found(dir); got != "3.0.0" {
		t.Errorf("Found = %q", got)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != noted {
		t.Errorf("it wrote: %s %v", b, err)
	}
	// what was found for another channel is not told
	if _, err := Choose(dir, Beta, ""); err != nil {
		t.Fatal(err)
	}
	if got := Found(dir); got != "" {
		t.Errorf("of another channel: %q", got)
	}
}
