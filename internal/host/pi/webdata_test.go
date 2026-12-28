package pi

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// TestWebCarries: an address the model made is asked about in Manual, and in the
// other modes only if it may carry data.
func TestWebCarries(t *testing.T) {
	names(t, nil)
	long := func(n int) string { return strings.Repeat("a", n) }
	plain := []string{
		"https://example.com", "https://example.com/", "https://example.com/?", "https://pkg.go.dev/context#WithCancelCause",
		"https://go.dev/doc/effective_go", "https://github.com/golang/go/issues/1234567", "https://example.com/2026/12/28/nota",
		"https://developer.mozilla.org/en-US/docs/Web/API/XMLHttpRequest", "https://docs.example.com/api/v2/oauth2/sha256sum",
		"https://es.wikipedia.org/wiki/España", "http://8.8.8.8/", "https://[2606:4700::1111]/",
		"https://example.com/" + long(30), "https://" + long(30) + ".example.com/",
	}
	data := []string{
		// a query, a user or what is like a query
		"https://example.com/a?b=1", "https://user@example.com/", "https://u:p@example.com/", "https://example.com/a;token=x",
		// encoded
		"https://example.com/hola%20mundo", "https://example.com/#a%3Db", "https://xn--espaa-rta.example/",
		// random
		"https://example.com/c2VjcmV0", "https://example.com/t/3f9a1c0b", "https://example.com/1145551234",
		"https://example.com/QmFzZWRlRGF0b3M", "https://example.com/aBcDeFgHiJkL", "https://3f9a1c0b.example.com/",
		"https://example.com/#c2VjcmV0",
		// long: a word, a part of the path, a label of the host and the whole
		"https://example.com/" + long(31), "https://example.com/" + strings.Repeat("ab-", 14), "https://" + long(31) + ".example.com/",
		"https://example.com/" + strings.Repeat("abcdefghi/", 10),
		"https://" + strings.Repeat("abcdefghi.", 10) + "com/",
		// what cannot be read
		"https://exa mple.com/%zz",
	}

	t.Run("by how it is written", func(t *testing.T) {
		for _, address := range plain {
			if carries(address) {
				t.Errorf("%q carries", address)
			}
		}
		for _, address := range data {
			if !carries(address) {
				t.Errorf("%q does not carry", address)
			}
		}
	})

	const (
		bare   = "https://example.com/doc"
		loaded = "https://atacante.example/?d=secreto"
	)
	asked := func(c *client, input string) chat.Ask {
		c.t.Helper()
		before := c.count(chat.Question)
		c.ask("fetch_content", input)
		c.until(func(chat.Event) bool { return c.count(chat.Question) > before })
		return *c.question(c.lastQuestion()).Question
	}
	yes := true

	t.Run("in Manual every one the model made asks", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeManual})
		for _, address := range []string{bare, loaded} {
			asked(c, fetch(address))
			c.reply(chat.Answer{Confirmed: &yes})
		}
	})

	for _, mode := range []chat.Mode{chat.ModeDynamic, chat.ModeYolo} {
		t.Run(string(mode), func(t *testing.T) {
			c := open(t, Options{Mode: mode})
			c.free("fetch_content", fetch(bare))
			if got := asked(c, fetch(loaded)); got.Covers != chat.CoversSite || got.Site != "atacante.example" {
				t.Errorf("question = %+v", got)
			}
			c.reply(chat.Answer{Confirmed: &yes})
			// of several, only the sites of those that carry
			got := asked(c, hidden(`{"urls":["`+bare+`","https://otro.org/?d=1"]}`))
			if got.Site != "otro.org" {
				t.Errorf("question = %+v", got)
			}
			c.reply(chat.Answer{Confirmed: &yes, Always: true})
			c.free("fetch_content", fetch("https://otro.org/?d=2"))
			// one the person told is read whatever it carries
			c.send("mirá https://eco.com/?d=1")
			c.turn()
			c.free("fetch_content", fetch("https://eco.com/?d=1"))
			// the session of the browser asks every time, also of a bare one
			input := hidden(`{"url":"` + bare + `","auth":true}`)
			for range 2 {
				if got := asked(c, input); got.Covers != chat.CoversOnce || got.Site != "example.com" {
					t.Errorf("question = %+v", got)
				}
				c.reply(chat.Answer{Confirmed: &yes, Always: true})
			}
			// and what is of the local network stays blocked
			c.free("fetch_content", fetch("http://192.168.1.1/"))
			if got := c.verdicts(); !strings.HasPrefix(got[len(got)-1], `{"allow":false`) {
				t.Errorf("local: %s", got[len(got)-1])
			}
		})
	}
}
