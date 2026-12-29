package chat

import (
	"reflect"
	"testing"
)

// TestCached: a sum carries what is estimated, does not take as partial what a
// plan covers, and counts apart what was sent and what came from the cache.
func TestCached(t *testing.T) {
	spend := func(c *Chat, s Spend) { c.Apply(Event{Type: Usage, Usage: &s}) }

	t.Run("estimated and plan", func(t *testing.T) {
		var c Chat
		spend(&c, Spend{Input: ptr(1), Cost: ptr(0.5), Estimated: true})
		spend(&c, Spend{Input: ptr(1), Cost: ptr(0.25)})
		if !c.Usage.Estimated || c.Usage.Partial || c.Usage.Plan {
			t.Errorf("usage = %+v", c.Usage)
		}
		spend(&c, Spend{Input: ptr(1), Plan: true})
		if c.Usage.Partial || !c.Usage.Plan || *c.Usage.Cost != 0.75 {
			t.Errorf("with a plan: %+v", c.Usage)
		}
		spend(&c, Spend{Input: ptr(1), Cost: ptr(0.25), Review: true})
		if c.Usage.Plan || c.Reviewing.Estimated {
			t.Errorf("after it: %+v, reviewing %+v", c.Usage, c.Reviewing)
		}
	})

	t.Run("the cache", func(t *testing.T) {
		var c Chat
		spend(&c, Spend{Input: ptr(10), Output: ptr(99), CacheRead: ptr(80), CacheWrite: ptr(10)})
		want := CacheUse{Sent: ptr(100), Cached: ptr(80)}
		if !reflect.DeepEqual(c.Cache, want) {
			t.Errorf("cache = %+v", c.Cache)
		}
		before := c.Cache
		spend(&c, Spend{Input: ptr(100)})
		want = CacheUse{Sent: ptr(200), Cached: ptr(80), Partial: true}
		if !reflect.DeepEqual(c.Cache, want) || *before.Sent != 100 {
			t.Errorf("a part: %+v, before %d", c.Cache, *before.Sent)
		}
	})

	t.Run("not told", func(t *testing.T) {
		var c Chat
		spend(&c, Spend{Input: ptr(10), Output: ptr(1)})
		if c.Cache.Cached != nil {
			t.Errorf("cache = %+v", c.Cache)
		}
		spend(&c, Spend{Input: ptr(10), CacheRead: ptr(10)})
		if c.Cache.Cached == nil || !c.Cache.Partial || *c.Cache.Sent != 30 {
			t.Errorf("told later: %+v", c.Cache)
		}
	})
}
