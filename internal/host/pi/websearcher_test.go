package pi

import (
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestWebSearcher: on automatic the search may go to another searcher if one
// fails; a fixed one is the only one it goes to, and the question and the step
// say so.
func TestWebSearcher(t *testing.T) {
	t.Run("the one chosen is told to Pi, and only one that is known", func(t *testing.T) {
		webCopy(t)
		for chosen, want := range map[string]string{"": "", "auto": "", "brave": "brave", "nope": ""} {
			s := &Session{opts: Options{Searcher: chosen}, home: t.TempDir()}
			if _, env := s.webLaunch(); !slices.Contains(env, "NXY_WEB_SEARCHER="+want) {
				t.Errorf("%q: %v", chosen, env)
			}
		}
	})

	t.Run("the question and the step of a fixed one say it", func(t *testing.T) {
		yes := true
		for found, fixed := range map[string]bool{
			`{"providers":["brave"],"key":true,"fixed":true}`: true,
			`{"providers":["brave"],"key":true}`:              false,
		} {
			c := open(t, Options{Searchers: &fakeSearchers{}})
			got := c.asked(found, "web_search", `{"query":"go"}`)
			if got.Search == nil || got.Search.Fixed != fixed {
				t.Errorf("%s: question %+v", found, got.Search)
			}
			c.reply(chat.Answer{Confirmed: &yes})
			if !fixed {
				continue
			}
			i := slices.IndexFunc(c.chat.Items, func(it chat.Item) bool { return it.Web != nil })
			if i < 0 || !c.chat.Items[i].Web.Fixed || c.chat.Items[i].Web.Searcher != "Brave" {
				t.Errorf("%s: step %+v", found, c.chat.Items)
			}
		}
	})

	t.Run("the extension tells the searcher and fixes the chosen one", testWebSearcher)
}
