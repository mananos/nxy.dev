package pi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/scout"
)

// fakeLocator finds what it is given, whatever it is asked.
type fakeLocator struct {
	mu    sync.Mutex
	found []scout.Place
	asked []string
	// hang set makes a search take until it is closed, whatever its context says
	hang chan struct{}
}

func (l *fakeLocator) Places(_ context.Context, dir, query string, o scout.SearchOpts) scout.Found {
	l.mu.Lock()
	users := ""
	if o.Codegraph {
		users = " +users"
	}
	l.asked = append(l.asked, dir+"|"+query+users)
	l.mu.Unlock()
	if l.hang != nil {
		<-l.hang
	}
	return scout.Found{Places: l.found}
}

func (l *fakeLocator) calls() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.asked)
}

// locate has the fake run nxy_locate, and returns the step and what the model got.
func (c *client) locate(input string) (chat.Item, memoryReply) {
	c.t.Helper()
	it := c.memorize(locateTool, input)
	return it, c.given()
}

func TestLocateTool(t *testing.T) {
	two := []scout.Place{
		{Path: "src/total.go", Line: 41, Kind: "function", Name: "Total", Text: "func (c *Cart) Total() int {", Source: "index"},
		{Path: "src/send.go", Line: 12, Kind: "use", Name: "Total", Text: "  return c.Total()", Source: "text"},
	}

	t.Run("the model gets a short list and the step has the places", func(t *testing.T) {
		l := &fakeLocator{found: two}
		c := open(t, Options{Locator: l})
		it, got := c.locate(`{"query":"Total"}`)
		want := "src/total.go:41  func (c *Cart) Total() int {\nsrc/send.go:12  " + es.Say("pi.places.use") + ": return c.Total()"
		if got.Failed || got.Text != want {
			t.Errorf("given = %v %q, want %q", got.Failed, got.Text, want)
		}
		if it.Failed || it.Action != chat.ActionLocate || it.Count == nil || *it.Count != 2 || !slices.Equal(it.Places, []chat.Place{
			{Path: "src/total.go", Line: 41, What: "func (c *Cart) Total() int {"},
			{Path: "src/send.go", Line: 12, What: "return c.Total()"},
		}) {
			t.Errorf("step = %+v", it)
		}
		if _, got := c.locate(`{"query":"Total","users":true}`); got.Failed {
			t.Errorf("given = %+v", got)
		}
		if want := []string{c.s.opts.Dir + "|Total", c.s.opts.Dir + "|Total +users"}; !slices.Equal(l.calls(), want) {
			t.Errorf("asked = %q, want %q", l.calls(), want)
		}
	})

	t.Run("nothing found is said", func(t *testing.T) {
		c := open(t, Options{Locator: &fakeLocator{}})
		it, got := c.locate(`{"query":"nada"}`)
		if got.Failed || got.Text != es.Say("pi.places.nothing") || got.Text == "pi.places.nothing" {
			t.Errorf("given = %+v", got)
		}
		if it.Count == nil || *it.Count != 0 || len(it.Places) != 0 {
			t.Errorf("step = %+v", it)
		}
	})

	t.Run("without a search it says it could not", func(t *testing.T) {
		c := open(t, Options{})
		it, got := c.locate(`{"query":"Total"}`)
		if !got.Failed || got.Text != es.Say("pi.places.unsearched") || !it.Failed || it.Count != nil {
			t.Errorf("given = %+v, step = %+v", got, it)
		}
	})

	t.Run("a search that takes too long is given up", func(t *testing.T) {
		hang := make(chan struct{})
		defer close(hang)
		c := open(t, Options{Locator: &fakeLocator{hang: hang}, seek: 50 * time.Millisecond})
		if _, got := c.locate(`{"query":"Total"}`); !got.Failed || got.Text != es.Say("pi.places.unsearched") {
			t.Errorf("given = %+v", got)
		}
	})

	t.Run("closing does not wait for a search", func(t *testing.T) {
		hang := make(chan struct{})
		defer close(hang)
		l := &fakeLocator{hang: hang}
		c := open(t, Options{Locator: l})
		c.send(`memoria nxy_locate {"query":"Total"}`)
		for deadline := time.Now().Add(treeWait); len(l.calls()) == 0 && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		closed := make(chan error, 1)
		go func() { closed <- c.s.Close() }()
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Fatal("Close waits for the search")
		}
	})

	t.Run("it runs without asking and without review, also in a folder not trusted", func(t *testing.T) {
		no := false
		for _, mode := range []chat.Mode{chat.ModeManual, chat.ModeDynamic, chat.ModeYolo, chat.ModeAuto} {
			for _, trust := range []*bool{nil, &no} {
				c := open(t, Options{Mode: mode, Trust: trust, Locator: &fakeLocator{found: two}})
				c.free(locateTool, `{"query":"Total"}`)
				if got := c.lastVerdict(); !got.Allow || got.Review != nil {
					t.Errorf("%s: %+v", mode, got)
				}
				if it, got := c.locate(`{"query":"Total"}`); got.Failed || len(it.Places) != 2 {
					t.Errorf("%s: %+v, %+v", mode, got, it)
				}
			}
		}
	})

	t.Run("one that gets nowhere is noticed", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		one := step(locateTool, `{"query":"Total"}`, "nada", false)
		c.run(one, one, one, one)
		c.stuckAsked()
	})

	t.Run("nothing of a file with keys nor out of the project", func(t *testing.T) {
		l := &fakeLocator{}
		c := open(t, Options{Locator: l})
		dir, outside := c.s.opts.Dir, t.TempDir()
		for _, name := range []string{".env", ".env.local", "id.pem", "server.key", "auth.json", ".credentials.json", ".aws/credentials", ".ssh/id_rsa", "src/total.go"} {
			writeFile(t, filepath.Join(dir, filepath.FromSlash(name)), "CLAVE=ZAFIRO\n")
		}
		writeFile(t, filepath.Join(outside, "fuera.go"), "ZAFIRO\n")
		writeFile(t, filepath.Join(outside, ".env"), "ZAFIRO\n")
		linkDir(t, outside, filepath.Join(dir, "afuera"))
		linkDir(t, filepath.Join(dir, ".aws"), filepath.Join(dir, "nube"))
		rel, err := filepath.Rel(dir, filepath.Join(outside, "fuera.go"))
		if err != nil {
			t.Fatal(err)
		}
		hidden := []string{
			".env", ".env.local", "src/../.env", "id.pem", "server.key", "auth.json", ".credentials.json",
			".aws/credentials", ".ssh/id_rsa", "nube/credentials", "afuera/fuera.go", "afuera/.env",
			filepath.ToSlash(rel), "src/../../fuera.go", filepath.Join(outside, "fuera.go"), filepath.Join(dir, ".env"),
		}
		for _, path := range hidden {
			l.found = append(l.found, scout.Place{Path: path, Line: 1, Kind: "use", Name: "ZAFIRO", Text: "CLAVE=ZAFIRO", Source: "text"})
		}
		l.found = append(l.found, scout.Place{Path: "src/total.go", Line: 3, Kind: "use", Text: "Total()"})
		it, got := c.locate(`{"query":"Total"}`)
		if got.Failed || strings.Contains(got.Text, "ZAFIRO") || strings.Count(got.Text, "\n") != 0 || !strings.HasPrefix(got.Text, "src/total.go:3 ") {
			t.Errorf("given = %q", got.Text)
		}
		if len(it.Places) != 1 || it.Places[0].Path != "src/total.go" || *it.Count != 1 {
			t.Errorf("step = %+v", it.Places)
		}
	})

	t.Run("a link to a file with keys or out of the project", func(t *testing.T) {
		l := &fakeLocator{}
		c := open(t, Options{Locator: l})
		dir, outside := c.s.opts.Dir, t.TempDir()
		writeFile(t, filepath.Join(dir, ".env"), "CLAVE=ZAFIRO\n")
		writeFile(t, filepath.Join(outside, "fuera.go"), "ZAFIRO\n")
		linkFile(t, filepath.Join(dir, ".env"), filepath.Join(dir, "a.go"))
		linkFile(t, filepath.Join(outside, "fuera.go"), filepath.Join(dir, "b.go"))
		l.found = []scout.Place{{Path: "a.go", Line: 1, Text: "CLAVE=ZAFIRO"}, {Path: "b.go", Line: 1, Text: "ZAFIRO"}}
		if it, got := c.locate(`{"query":"ZAFIRO"}`); got.Text != es.Say("pi.places.nothing") || len(it.Places) != 0 {
			t.Errorf("given = %q", got.Text)
		}
	})

	t.Run("it is declared without naming any program", func(t *testing.T) {
		var tools []struct {
			Name, Description string
			Parameters        struct {
				Properties map[string]struct{ Type, Description string }
				Required   []string
			}
		}
		if err := json.Unmarshal(saveTools, &tools); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(tools, func(one struct {
			Name, Description string
			Parameters        struct {
				Properties map[string]struct{ Type, Description string }
				Required   []string
			}
		}) bool {
			return one.Name == locateTool
		})
		if i < 0 {
			t.Fatalf("save.json = %+v", tools)
		}
		p := tools[i].Parameters
		if !slices.Equal(p.Required, []string{"query"}) || p.Properties["query"].Type != "string" || p.Properties["users"].Type != "boolean" {
			t.Errorf("parameters = %+v", p)
		}
		said := strings.ToLower(string(saveTools))
		for _, program := range []string{"ripgrep", "codegraph", "rtk", `\brg\b`} {
			if strings.Contains(said, program) {
				t.Errorf("save.json names %s", program)
			}
		}
		if !strings.Contains(extensionWords(es), es.Say("pi.places.unanswered")) || !strings.Contains(string(extensionSource), `nxy_locate: "unlocated"`) {
			t.Error("the extension has no words for a search without answer")
		}
	})
}
