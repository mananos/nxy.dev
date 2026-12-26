package sessions

import (
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// Sent is the last n different messages the person sent in the sessions of the
// folder dir, the oldest first. A session that cannot be read is skipped, and so
// is a message that had images: their data are not kept.
func (s *Store) Sent(dir string, n int) ([]string, error) {
	entries, err := s.List(dir) // the last active first
	if err != nil {
		return nil, err
	}
	var out []string // the newest first
	seen := map[string]bool{}
	for _, e := range entries {
		if len(out) >= n {
			break
		}
		if e.Err != nil {
			continue
		}
		base, err := s.path(dir, e.Header.ID)
		if err != nil {
			continue
		}
		r, err := replay(base + ".jsonl")
		if err != nil {
			continue
		}
		for _, rec := range slices.Backward(r.Records) {
			ev := rec.Event
			if len(out) >= n || ev == nil || ev.Type != chat.User || len(ev.Images) > 0 || strings.TrimSpace(ev.Text) == "" || seen[ev.Text] {
				continue
			}
			seen[ev.Text] = true
			out = append(out, ev.Text)
		}
	}
	slices.Reverse(out)
	return out, nil
}
