package pi

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestNearLimitWarnedOnce: the warning of a limit that is close does not come
// back in another chat of the shell, nor on opening it again, until the window
// renews.
func TestNearLimitWarnedOnce(t *testing.T) {
	record := func(r map[string]any) string {
		b, _ := json.Marshal(r)
		return string(b)
	}
	told, _ := json.Marshal(map[string]any{"provider": "claude-bridge", "headers": unified("0.43", "0.85")})
	records, _ := json.Marshal([]string{record(map[string]any{"type": "extension_ui_request", "id": "l",
		"method": "setStatus", "statusKey": "nxy:limites", "statusText": string(told)})})
	// warnings are those a chat gives after a response with those headers
	warnings := func(t *testing.T, shared *Told) (n int) {
		t.Helper()
		c := open(t, Options{Told: shared, Env: []string{fakeModeVar + "=solo puente"}})
		c.send("registros " + string(records))
		c.until(ofType(chat.TurnEnded))
		for _, e := range c.events {
			if e.Type == chat.Notice && e.Level == "warning" {
				n++
			}
		}
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		return n
	}

	t.Run("another chat of the same shell", func(t *testing.T) {
		shared := &Told{}
		if a, b := warnings(t, shared), warnings(t, shared); a != 1 || b != 0 {
			t.Errorf("warnings = %d and %d", a, b)
		}
	})

	t.Run("the shell opened again", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "shell", "warned.json")
		if a, b := warnings(t, &Told{File: file}), warnings(t, &Told{File: file}); a != 1 || b != 0 {
			t.Errorf("warnings = %d and %d", a, b)
		}
	})

	t.Run("a broken file does not keep it from opening", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "warned.json")
		writeFile(t, file, "{roto")
		if a, b := warnings(t, &Told{File: file}), warnings(t, &Told{File: file}); a != 1 || b != 0 {
			t.Errorf("warnings = %d and %d", a, b)
		}
	})
}
