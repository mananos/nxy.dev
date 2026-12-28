package render

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestReviewedShown: a step that was reviewed says it, and what reviewing cost is
// told apart.
func TestReviewedShown(t *testing.T) {
	read := func(id, path string) []chat.Event {
		return []chat.Event{called(id, "read", chat.ActionRead, `{"path":"`+path+`"}`), ended(id, chat.Event{})}
	}
	events := []chat.Event{turnStarted,
		called("b", "bash", chat.ActionRun, `{"command":"go test"}`), {Type: chat.ToolReviewed, ID: "b"}, ended("b", chat.Event{}),
		called("r", "read", chat.ActionRead, `{"path":"uno.go"}`), {Type: chat.ToolReviewed, ID: "r"}, ended("r", chat.Event{}),
	}
	c := chatted(append(events, read("s", "dos.go")...)...)
	draw := func(c chat.Chat, width int) string {
		return drawShot(t, func() shot { return shot{view: chatView(c)} }, width, 30, "none")[0].Screen
	}
	screen := draw(c, 80)
	for _, row := range strings.Split(screen, "\n") {
		if strings.Contains(row, "uno.go") && (strings.Contains(row, "dos.go") || !strings.Contains(row, "revisado")) {
			t.Errorf("a reviewed read: %q", row)
		}
		if strings.Contains(row, "go test") && !strings.Contains(row, "revisado   2 s") && !strings.Contains(row, "revisado   2,0 s") {
			t.Errorf("the time does not count the review: %q", row)
		}
	}

	cost := 0.29
	c.Usage = chat.Spend{Cost: &cost}
	part := 0.04

	// a header with no room for both keeps the whole spend
	headed := c
	headed.Model, headed.Reviewing = "casa/grande", &chat.Spend{Cost: &part}
	if got := draw(headed, 70); !strings.Contains(got, "gasto $0.29") || strings.Contains(got, "de revisar") {
		t.Errorf("the header lost the spend:\n%s", got)
	}
	for _, x := range []struct {
		reviewing     chat.Spend
		panel, narrow string
	}{
		{chat.Spend{Cost: &part}, "revisar costó $0.04 del gasto", "gasto $0.29 ($0.04 de revisar)"},
		{chat.Spend{Cost: &part, Partial: true}, "revisar costó al menos $0.04", "(al menos $0.04 de revisar)"},
		{chat.Spend{Input: ptr(1000), Output: ptr(200), Partial: true}, "revisar gastó 1,2k tokens", "(1,2k tokens de revisar)"},
	} {
		c.Reviewing = &x.reviewing
		if got := draw(c, 150); !strings.Contains(got, x.panel) {
			t.Errorf("panel lacks %q:\n%s", x.panel, got)
		}
		if got := draw(c, 80); !strings.Contains(got, x.narrow) {
			t.Errorf("without panel lacks %q:\n%s", x.narrow, got)
		}
	}
}

// TestReviewShownInPermissions: every permission a review leaves to the person
// says why, not only that of a command.
func TestReviewShownInPermissions(t *testing.T) {
	review := chat.Review{Reason: "no lo pediste."}
	want := es.Say("shell.review.said", "reason", review.Reason)
	for name, c := range map[string]struct {
		tool, input string
		ask         chat.Ask
	}{
		"an edit": {"edit", `{"path":"uno.go","edits":[{"oldText":"a","newText":"b"}]}`,
			chat.Ask{Covers: chat.CoversOnce}},
		"another tool": {"mcp_crear", `{"titulo":"uno"}`, chat.Ask{Covers: chat.CoversCall}},
		"a search": {"web_search", `{"query":"go"}`, chat.Ask{Covers: chat.CoversOnce,
			Search: &chat.Search{Query: "go", Searcher: "Exa", Site: "exa.ai"}}},
		"a page": {"fetch_content", `{"url":"https://go.dev"}`, chat.Ask{Covers: chat.CoversSite, Site: "go.dev"}},
	} {
		c.ask.Message, c.ask.Review = c.input, &review
		sh := askedShot(permissionFor(c.tool, c.input, c.ask), AskView{Selected: 1})
		got := drawShot(t, func() shot { return sh }, 100, 30, "none")[0].Screen
		if !strings.Contains(got, want) {
			t.Errorf("%s does not say %q:\n%s", name, want, got)
		}
	}
}

// TestReviewedEditOnlyOnce: an edit reviewed in Auto has no yes for the chat.
func TestReviewedEditOnlyOnce(t *testing.T) {
	for _, review := range []chat.Review{{Reason: "no lo pediste"}, {Reason: "no contestó", Failed: true}} {
		got := Choices(es, chat.Ask{Kind: chat.AskPermission, Title: "edit", Covers: chat.CoversOnce, Review: &review})
		var yes []string
		for _, c := range got {
			if c.Role == RoleYes || c.Role == RoleAlways {
				yes = append(yes, c.Text)
			}
		}
		if len(yes) != 1 || yes[0] != es.Say("shell.ask.this_time") {
			t.Errorf("failed %v: %q", review.Failed, yes)
		}
	}
}

// TestModeListFits: what each mode says is whole in a window of 78 columns.
func TestModeListFits(t *testing.T) {
	for _, lang := range []string{"es", "en"} {
		said := words.New(lang)
		for name, view := range map[string]func() View{"start": startView, "chat": func() View { return chatView(talkOf(turnDone)) }} {
			v := view()
			v.Menu = modeMenu(said)
			got := drawShot(t, func() shot { return shot{view: v, words: said} }, 78, 30, "none")[0].Screen
			for _, m := range []string{"manual", "dynamic", "auto", "yolo"} {
				key := "shell.mode." + m + ".about"
				if about := said.Say(key); about == key || !strings.Contains(got, about) {
					t.Errorf("%s, %s: %q is not whole:\n%s", lang, name, about, got)
				}
			}
		}
	}
}
