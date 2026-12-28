package pi

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// webEnd translates the end of a tool as Pi tells it: the mark of nxy goes in a
// block before what the tool says.
func webEnd(t *testing.T, tool, text, details string, failed bool) chat.Event {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"type": "tool_execution_end", "toolCallId": "c", "toolName": tool, "isError": failed,
		"result": map[string]any{
			"content": []map[string]string{{"type": "text", "text": "comes from the web."}, {"type": "text", "text": text}},
			"details": json.RawMessage(details),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tr := translator{words: es}
	out := tr.translate(line)
	if len(out) != 1 {
		t.Fatalf("%s: %+v", tool, out)
	}
	return out[0]
}

func TestWebResults(t *testing.T) {
	const (
		doc  = "https://pkg.go.dev/context"
		blog = "https://go.dev/blog/context"
	)
	want := func(t *testing.T, e chat.Event, web *chat.Web) {
		t.Helper()
		if !reflect.DeepEqual(e.Web, web) {
			t.Errorf("web = %+v, want %+v (%s)", e.Web, web, e.Text)
		}
	}

	t.Run("the actions of the tools of the web", func(t *testing.T) {
		for tool, action := range map[string]chat.Action{
			"web_search": chat.ActionWebSearch, "source_check": chat.ActionWebSearch,
			"fetch_content": chat.ActionWebRead, "get_search_content": chat.ActionWebRead, "web_enable": "",
		} {
			if got := actionOf(tool); got != action {
				t.Errorf("%s: %q, want %q", tool, got, action)
			}
		}
	})

	t.Run("what was searched, with what and what it found", func(t *testing.T) {
		text := "**Provider:** exa\n\n1. context package - Go Packages\n   " + doc + "\n\n2. Go Concurrency Patterns: Context\n   " + blog +
			"\n---\nFull search results are stored as responseId \"a\"."
		details := `{"queries":["go context"],"queryCount":1,"successfulQueries":1,"totalResults":2,"queryProviders":[{"query":"go context","providers":["exa"]}]}`
		web := &chat.Web{Searcher: "Exa", Found: ptr(2), Pages: []chat.Page{
			{URL: doc, Title: "context package - Go Packages"}, {URL: blog, Title: "Go Concurrency Patterns: Context"},
		}}
		e := webEnd(t, "web_search", text, details, false)
		want(t, e, web)

		// it is kept in the item, also in a chat that was saved
		saved, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var read chat.Event
		if err := json.Unmarshal(saved, &read); err != nil {
			t.Fatal(err)
		}
		var c chat.Chat
		c.Apply(chat.Event{Type: chat.TurnStarted})
		c.Apply(chat.Event{Type: chat.ToolStarted, ID: "c", Tool: "web_search", Action: chat.ActionWebSearch})
		c.Apply(read)
		if it := c.Items[len(c.Items)-1]; !reflect.DeepEqual(it.Web, web) {
			t.Errorf("item = %+v", it.Web)
		}

		// cut, only the count of the tool says how many there were
		cut := webEnd(t, "web_search", "1. A\n   "+doc, `{"queryCount":1,"successfulQueries":1,"totalResults":5,"truncated":true,"queryProviders":[{"providers":["exa","brave"]}]}`, false)
		want(t, cut, &chat.Web{Searcher: "Exa, Brave", Found: ptr(5), Pages: []chat.Page{{URL: doc, Title: "A"}}})

		// a page without a title
		none := webEnd(t, "web_search", "1. N/A\n   "+doc, `{"queryCount":1,"successfulQueries":1,"totalResults":1,"queryProviders":[{"providers":["exa"]}]}`, false)
		want(t, none, &chat.Web{Searcher: "Exa", Found: ptr(1), Pages: []chat.Page{{URL: doc}}})

		// what an answer lists is not a source
		answered := webEnd(t, "web_search", "Steps:\n1. open\n   https://no.example.com/\n\n---\n\n**Sources:**\n1. A\n   "+doc,
			`{"queryCount":1,"successfulQueries":1,"totalResults":1,"queryProviders":[{"providers":["perplexity"]}]}`, false)
		want(t, answered, &chat.Web{Searcher: "Perplexity", Found: ptr(1), Pages: []chat.Page{{URL: doc, Title: "A"}}})

		check := webEnd(t, "source_check", "# Source check: algo",
			`{"searchCount":1,"sourceCount":1,"artifact":{"provider":"exa","sources":[{"url":"`+doc+`","title":"A"}]}}`, false)
		want(t, check, &chat.Web{Searcher: "Exa", Found: ptr(1), Pages: []chat.Page{{URL: doc, Title: "A"}}})
	})

	t.Run("which page was read and which part of how many", func(t *testing.T) {
		single := `{"urls":["` + doc + `"],"urlCount":1,"successful":1,"title":"context","totalChars":100000,`
		e := webEnd(t, "fetch_content", "page\n\n---\nShowing 26000 of 100000 chars, 1 of 2 bytes.", single+`"truncated":true}`, false)
		want(t, e, &chat.Web{Pages: []chat.Page{{URL: doc, Title: "context"}}, Part: 1, Parts: 4})
		// a whole page has no parts, whatever it says
		e = webEnd(t, "fetch_content", "Showing 1 of 9 chars", single+`"truncated":false}`, false)
		want(t, e, &chat.Web{Pages: []chat.Page{{URL: doc, Title: "context"}}})

		stored := func(offset string) *chat.Web {
			return webEnd(t, "get_search_content", "# context", `{"url":"`+doc+`","title":"context","contentLength":100000,"offset":`+offset+`,"limit":30000,"truncated":true}`, false).Web
		}
		for offset, part := range map[string]int{"0": 1, "26000": 2, "56000": 3, "90000": 4} {
			if got := stored(offset); got == nil || got.Part != part || got.Parts != 4 {
				t.Errorf("offset %s: %+v", offset, got)
			}
		}

		several := webEnd(t, "fetch_content", "## Fetched URLs\n\n- context (12 chars)\n- "+blog+": Error - HTTP 404: Not Found\n\n---\nUse it.",
			`{"urls":["`+doc+`","`+blog+`"],"urlCount":2,"successful":1}`, false)
		want(t, several, &chat.Web{Pages: []chat.Page{{URL: doc, Title: "context"}}})
	})

	t.Run("why it could not", func(t *testing.T) {
		failed := func(message string) *chat.Web {
			return webEnd(t, "web_search", "**Provider:** exa\n\nError: "+message+"\n",
				`{"queryCount":1,"successfulQueries":0,"totalResults":0,"queryProviders":[{"providers":["exa"]}]}`, true).Web
		}
		for message, reason := range map[string]chat.WebReason{
			"fetch failed":                               chat.WebOffline,
			"getaddrinfo ENOTFOUND mcp.exa.ai":           chat.WebOffline,
			"brave search failed (network): socket":      chat.WebOffline,
			"Exa's free MCP search hit its rate limit.":  chat.WebLimit,
			"Brave API error 429: Too Many Requests":     chat.WebLimit,
			"tavily search failed (quota): out of money": chat.WebLimit,
		} {
			if got := failed(message); !reflect.DeepEqual(got, &chat.Web{Searcher: "Exa", Reason: reason}) {
				t.Errorf("%q: %+v", message, got)
			}
		}
		// thrown, without details
		want(t, webEnd(t, "web_search", "fetch failed", `{}`, true), &chat.Web{Reason: chat.WebOffline})
		check := webEnd(t, "source_check", "# Source check", `{"searchCount":1,"sourceCount":0,"artifact":{"provider":"exa","sources":[],"errors":[{"error":"fetch failed"}]}}`, true)
		want(t, check, &chat.Web{Searcher: "Exa", Reason: chat.WebOffline})

		// a redirect to the local network, stopped by the extension
		const local = "Blocked internal address for x.example.com: 192.168.0.1"
		e := webEnd(t, "fetch_content", "Error: "+local, `{"urls":["`+doc+`"],"urlCount":1,"successful":0,"error":"`+local+`"}`, true)
		want(t, e, &chat.Web{Pages: []chat.Page{{URL: doc}}, Reason: chat.WebLocal})
		e = webEnd(t, "fetch_content", "- "+doc+": Error - "+local, `{"urls":["`+doc+`"],"urlCount":2,"successful":0}`, true)
		want(t, e, &chat.Web{Pages: []chat.Page{{URL: doc}}, Reason: chat.WebLocal})
	})

	t.Run("what is not understood has nothing", func(t *testing.T) {
		for _, c := range []struct {
			tool, text, details string
			failed              bool
		}{
			{"web_search", "Error: something odd", `{"queryCount":1,"successfulQueries":0}`, true},
			{"web_search", "Error: No query provided", `{"error":"No query provided"}`, true},
			{"web_search", "ok", `"otra cosa"`, false},
			{"fetch_content", "Error: HTTP 429", `{"urls":["` + doc + `"],"urlCount":1,"successful":0,"error":"HTTP 429: slow down"}`, true},
			{"fetch_content", "ok", `{}`, false},
			{"get_search_content", "1. A\n   " + doc, `{"query":"x","resultCount":1}`, false},
			{"bash", "fetch failed", `{}`, true},
		} {
			want(t, webEnd(t, c.tool, c.text, c.details, c.failed), nil)
		}
	})

	t.Run("a failure is shown without the mark for the model", func(t *testing.T) {
		line, err := json.Marshal(map[string]any{
			"type": "tool_execution_end", "toolCallId": "c", "toolName": "fetch_content", "isError": true,
			"result": map[string]any{"content": []map[string]string{
				{"type": "text", "text": es.Say("pi.web.data")}, {"type": "text", "text": "Error: HTTP 404: Not Found"},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		tr := translator{words: es}
		if out := tr.translate(line); len(out) != 1 || out[0].Text != "Error: HTTP 404: Not Found" {
			t.Errorf("shown: %+v", out)
		}
	})

	t.Run("what nxy blocked for being of the local network says so", func(t *testing.T) {
		names(t, nil)
		c := open(t, Options{Mode: chat.ModeYolo})
		// ended asks to read it and returns what is told when the tool ends
		ended := func(call, url string) chat.Event {
			t.Helper()
			c.free("fetch_content", fetch(url))
			c.ends(call, "no", true)
			for _, e := range slices.Backward(c.events) {
				if e.Type == chat.ToolEnded {
					return e
				}
			}
			t.Fatalf("no end: %+v", c.events)
			return chat.Event{}
		}
		web := &chat.Web{Pages: []chat.Page{{URL: "http://192.168.0.1/"}}, Reason: chat.WebLocal}
		if e := ended("llamada-1", "http://192.168.0.1/"); !e.Blocked || !reflect.DeepEqual(e.Web, web) {
			t.Errorf("ended = %+v %+v", e, e.Web)
		}
		// another block has no reason of the web
		if e := ended("llamada-2", "file:///etc/passwd"); !e.Blocked || e.Web != nil {
			t.Errorf("ended = %+v %+v", e, e.Web)
		}
	})
}
