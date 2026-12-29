package pi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/scout"
)

const (
	locateTool = "nxy_locate"
	maxWhat    = 120   // the most that is said of a place, in characters
	useKind    = "use" // of a place where something is only named
)

// Locator finds the places of the code of dir to read for a question or a
// symbol. Its method may be called from any goroutine.
type Locator interface {
	Places(ctx context.Context, dir, query string, opts scout.SearchOpts) scout.Found
}

// locateRequest is what the extension puts in the placeholder of its input for
// nxy_locate.
type locateRequest struct {
	ID    string `json:"id"` // of the tool call
	Input struct {
		Query string `json:"query"`
		Users bool   `json:"users"`
	} `json:"input"`
}

// Shows reports whether the file at path, relative to dir or absolute, can be
// told of by a search of dir: it leads to a file of the project that holds no
// keys. One that cannot be told cannot.
func Shows(dir, path string) bool {
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if HoldsKeys(path) {
		return false
	}
	root, err := realFile(dir)
	if err != nil {
		return false
	}
	real, err := realFile(filepath.Clean(path))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, real)
	return err == nil && filepath.IsLocal(rel)
}

// locate runs nxy_locate aside: a search may take long. Without an answer in
// time, or once the Session closes, it could not.
func (s *Session) locate(r uiRequest) {
	var p locateRequest
	if s.stopping != nil || json.Unmarshal([]byte(r.Placeholder), &p) != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	l, w, dir := s.opts.Locator, s.opts.Words, s.opts.Dir
	unsearched := memoryReply{Text: w.Say("pi.places.unsearched"), Failed: true}
	if l == nil {
		s.tell(r.ID, unsearched)
		return
	}
	from, limit, done := s.proc, s.opts.seek, s.done
	quit := s.closed.Done()
	s.remembering.Add(1)
	go func() {
		defer s.remembering.Done()
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		found := make(chan []scout.Place, 1)
		// not waited for: what does not heed ctx is left behind
		go func() {
			shown := []scout.Place{}
			for _, at := range l.Places(ctx, dir, p.Input.Query, scout.SearchOpts{Codegraph: p.Input.Users}).Places {
				if Shows(dir, at.Path) {
					shown = append(shown, at)
				}
			}
			found <- shown
		}()
		out := remembered{from: from, id: r.ID, call: p.ID, reply: unsearched}
		select {
		case shown := <-found:
			out.reply = memoryReply{Text: w.Say("pi.places.nothing")}
			rows := make([]string, len(shown))
			out.places = make([]chat.Place, len(shown))
			for i, at := range shown {
				what := whatIs(at)
				out.places[i] = chat.Place{Path: at.Path, Line: at.Line, What: what}
				if at.Kind == useKind {
					what = w.Say("pi.places.use") + ": " + what
				}
				rows[i] = at.Path + ":" + strconv.Itoa(at.Line) + "  " + what
			}
			if len(rows) > 0 {
				out.reply.Text = strings.Join(rows, "\n")
			}
		case <-ctx.Done():
		case <-quit:
			return
		}
		select {
		case s.memorized <- out:
		case <-done:
		}
	}()
}

// whatIs is what there is at a place, in one short line.
func whatIs(p scout.Place) string {
	text := strings.Join(strings.Fields(p.Text), " ")
	if text == "" {
		text = strings.TrimSpace(p.Kind + " " + p.Name)
	}
	if r := []rune(text); len(r) > maxWhat {
		text = string(r[:maxWhat]) + "…"
	}
	return text
}

// found keeps the places of a search until its step ends.
func (s *Session) found(done remembered) {
	if done.places == nil {
		return
	}
	if s.located == nil {
		s.located = map[string][]chat.Place{}
	}
	s.located[done.call] = done.places
}
