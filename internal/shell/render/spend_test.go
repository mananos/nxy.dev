package render

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestPanelSpend: the panel says what came from the cache and what is estimated,
// and with a plan no price is said anywhere.
func TestPanelSpend(t *testing.T) {
	cached := func(partial bool) chat.Chat {
		c := talked(36000)
		c.Cache = chat.CacheUse{Sent: ptr(1000), Cached: ptr(866), Partial: partial}
		return c
	}
	shows := func(v View, said ...string) string {
		t.Helper()
		s, _ := drawn(t, v)
		mustContain(t, s.text(), said...)
		return s.text()
	}

	got := shows(View{Chat: cached(false), Title: "t"}, "86% salió de la caché")
	if strings.Contains(got, "al menos") || strings.Contains(got, "≈") {
		t.Errorf("whole and told:\n%s", got)
	}
	shows(View{Chat: cached(true), Title: "t"}, "al menos 86% salió de la caché")
	shows(View{Words: words.New("en"), Chat: cached(false), Title: "t"}, "86% came from the cache")
	shows(View{Words: words.New("en"), Chat: cached(true), Title: "t"}, "at least 86% came from the cache")
	unknown := talked(36000)
	unknown.Cache = chat.CacheUse{Sent: ptr(1000), Partial: true}
	if got := shows(View{Chat: unknown, Title: "t"}); strings.Contains(got, "caché") {
		t.Errorf("not told:\n%s", got)
	}

	c := talked(36000)
	c.Usage.Estimated = true
	shows(View{Chat: c, Title: "t"}, "gasto ≈ $0.50", "≈ estimado: el proveedor no lo dice")
	shows(View{Words: words.New("en"), Chat: c, Title: "t"}, "≈ $0.50", "≈ estimated: the provider does not say it")
	// where there is no panel, under the box or in the header
	shows(View{Chat: c, Width: 119, Height: 30}, "gasto ≈ $0.50")
	shows(View{Chat: c, Project: "tienda", Width: 119, Height: 30}, "gasto ≈ $0.50")
	c.Usage.Partial = true
	shows(View{Chat: c, Title: "t"}, "gasto al menos ≈ $0.50")

	c = talked(36000)
	c.Usage.Plan, c.Usage.Estimated = true, false
	c.Reviewing = &chat.Spend{Cost: ptr(0.04), Input: ptr(1000), Output: ptr(200)}
	for _, v := range []View{
		{Chat: c, Title: "t"},
		{Chat: c, Title: "t", Width: 119, Height: 30},
		{Chat: c, Project: "tienda", Width: 119, Height: 30},
		{Chat: c, Project: "tienda", Width: 80, Height: 24},
	} {
		if got := shows(v); strings.Contains(got, "$") || strings.Contains(got, "≈") || strings.Contains(got, "gasto $") {
			t.Errorf("a price with a plan:\n%s", got)
		}
	}
	shows(View{Chat: c, Title: "t"}, "revisar gastó 1,2k tokens")
}
