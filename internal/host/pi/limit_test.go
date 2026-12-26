package pi

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// credits is the kind of failure of a model that asks for them.
const credits = chat.Trouble("credits")

func TestLimit(t *testing.T) {
	notify := func(message string) string {
		b, _ := json.Marshal(map[string]any{"type": "extension_ui_request", "id": "n", "method": "notify",
			"notifyType": "warning", "message": message})
		return string(b)
	}
	ends := func(why string) string {
		b, _ := json.Marshal(map[string]any{"type": "message_end", "message": map[string]any{
			"role": "assistant", "content": []any{}, "stopReason": "error", "errorMessage": why}})
		return string(b)
	}
	warning := func(percent, window string) string {
		return notify("Claude rate limit warning: " + percent + "% used (" + window + ")")
	}
	const (
		reached = "Claude subscription rate limit reached (five_hour) — resets at 3:00:00 PM"
		unknown = "Claude subscription rate limit reached (seven_day) — resets at unknown"
		extra   = "Claude subscription rate limit reached (five_hour) — requests are now billed to Extra Usage until 3:00:00 PM"
		billed  = "Claude Code request billed to Extra Usage: no plan limit was reported as reached, so Anthropic may have read the system prompt as a third-party app, or this model needs usage credits on your plan"
		quota   = "Claude quota exceeded — rate limit (five_hour) — resets 3:00:00 PM: You're out of extra usage · resets 3pm"
	)

	// turn sends a message whose turn brings records, and gives the notices that
	// are of a failure or a warning, and how it ended.
	turn := func(t *testing.T, lang, mode string, records ...string) ([]chat.Event, chat.Turn) {
		t.Helper()
		c := open(t, Options{Words: words.New(lang), Env: []string{fakeModeVar + "=" + mode}})
		message, _ := json.Marshal(records)
		c.send("registros " + string(message))
		c.until(ofType(chat.TurnEnded))
		var out []chat.Event
		for _, e := range c.events {
			if e.Type == chat.Notice && e.Level != "note" {
				out = append(out, e)
			}
		}
		return out, c.chat.Turn
	}
	says := func(t *testing.T, text string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(text, w) {
				t.Errorf("%q does not say %q", text, w)
			}
		}
		for _, no := range []string{"Claude ", "Extra Usage", "resets", "pi.limit"} {
			if strings.Contains(text, no) {
				t.Errorf("%q says %q", text, no)
			}
		}
	}
	one := func(t *testing.T, got []chat.Event, trouble chat.Trouble, wants ...string) {
		t.Helper()
		if len(got) != 1 || got[0].Trouble != trouble {
			t.Fatalf("notices = %+v, want one of %q", got, trouble)
		}
		says(t, got[0].Text, wants...)
	}
	none := func(t *testing.T, got []chat.Event) {
		t.Helper()
		if len(got) != 0 {
			t.Fatalf("notices = %+v", got)
		}
	}

	for _, l := range []struct {
		lang                                                         string
		used, until, plan, extra, billed, credits, generic, rejected string
		windows                                                      map[string]string
	}{
		{lang: "es", used: "Llevás usado el ", until: "Se repone: 3:00:00 PM", plan: "Se llegó al límite", extra: "se cobran como uso extra",
			billed: "puede que este modelo pida créditos", credits: "pide créditos o uso extra", generic: "límite de uso o de saldo",
			rejected: "Pi rechazó el mensaje: ",
			windows: map[string]string{"five_hour": "de 5 horas", "seven_day": "semanal", "seven_day_opus": "semanal de Opus",
				"seven_day_sonnet": "semanal de Sonnet", "overage": "de uso extra", "": "límite de uso"}},
		{lang: "en", used: "You've used ", until: "Available again: 3:00:00 PM", plan: "limit of your plan was reached", extra: "billed as extra usage",
			billed: "this model may need credits", credits: "asks for credits or extra usage", generic: "usage or balance limit",
			rejected: "Pi rejected the message: ",
			windows: map[string]string{"five_hour": "5-hour", "seven_day": "weekly", "seven_day_opus": "weekly Opus",
				"seven_day_sonnet": "weekly Sonnet", "overage": "extra usage limit", "": "usage limit"}},
	} {
		t.Run(l.lang, func(t *testing.T) {
			for _, percent := range []string{"25", "79"} {
				got, _ := turn(t, l.lang, "solo puente", warning(percent, "five_hour"))
				none(t, got)
			}
			for _, percent := range []string{"80", "95"} {
				got, _ := turn(t, l.lang, "solo puente", warning(percent, "five_hour"))
				one(t, got, "", l.used+percent, l.windows["five_hour"])
			}
			for window, name := range l.windows {
				got, _ := turn(t, l.lang, "solo puente", warning("90", window))
				one(t, got, "", name)
			}

			got, ended := turn(t, l.lang, "solo puente", notify(reached), notify(reached))
			one(t, got, chat.TroubleLimit, l.plan, l.windows["five_hour"], l.until)
			if ended.Result != chat.Done {
				t.Errorf("turn = %+v", ended)
			}
			got, _ = turn(t, l.lang, "solo puente", notify(unknown))
			one(t, got, chat.TroubleLimit, l.plan, l.windows["seven_day"])
			if len(got) == 1 && strings.Contains(got[0].Text, "unknown") {
				t.Errorf("%q", got[0].Text)
			}
			got, _ = turn(t, l.lang, "solo puente", notify(extra))
			one(t, got, chat.TroubleLimit, l.extra)
			got, _ = turn(t, l.lang, "solo puente", notify(billed))
			one(t, got, credits, l.billed)

			for name, records := range map[string][]string{
				"held and failed": {notify(reached), ends(quota)},
				"only failed":     {ends(quota)},
				"other words":     {notify(reached), ends("se rompió")},
			} {
				got, ended = turn(t, l.lang, "solo puente", records...)
				none(t, got)
				if ended.Result != chat.Failed || ended.Trouble != chat.TroubleLimit {
					t.Errorf("%s: turn = %+v", name, ended)
				}
				says(t, ended.Error, l.plan, l.windows["five_hour"], l.until)
			}
			got, ended = turn(t, l.lang, "solo puente", notify(billed), ends("API Error: Usage credits are required for this model"))
			none(t, got)
			if ended.Trouble != credits {
				t.Errorf("turn = %+v", ended)
			}
			says(t, ended.Error, l.credits)

			// another provider: its notices are not read, its failures are
			got, ended = turn(t, l.lang, "", notify(reached), ends("429 Too Many Requests"))
			if len(got) != 1 || got[0].Text != reached {
				t.Errorf("notices = %+v", got)
			}
			if ended.Trouble != chat.TroubleLimit {
				t.Errorf("turn = %+v", ended)
			}
			says(t, ended.Error, l.generic)
			_, ended = turn(t, l.lang, "", ends("402 This request requires more credits, or fewer max_tokens"))
			if ended.Trouble != credits {
				t.Errorf("turn = %+v", ended)
			}
			says(t, ended.Error, l.credits)

			// a rejected message
			for _, mode := range []string{"solo puente", ""} {
				c := open(t, Options{Words: words.New(l.lang), Env: []string{fakeModeVar + "=" + mode}})
				records := []string{quota}
				if mode != "" {
					records = []string{notify(reached), quota}
				}
				message, _ := json.Marshal(records)
				err := c.s.Send("rechaza " + string(message))
				var no *chat.Problem
				if !errors.As(err, &no) || no.Trouble != chat.TroubleLimit && no.Trouble != credits {
					t.Fatalf("err = %v", err)
				}
				c.until(ofType(chat.Notice))
				for c.events[len(c.events)-1].Level == "note" {
					c.until(ofType(chat.Notice))
				}
				c.send("hola")
				c.until(ofType(chat.TurnEnded))
				var got []string
				for _, e := range c.events {
					if e.Type == chat.Notice && e.Level != "note" {
						got = append(got, e.Text)
					}
				}
				if !slices.Equal(got, []string{words.New(l.lang).Error(err)}) {
					t.Fatalf("notices = %q", got)
				}
				want := l.plan
				if mode == "" {
					want = l.credits
				}
				says(t, got[0], l.rejected, want)
			}
		})
	}

	for _, message := range []string{
		"Usage credits are required for this model",
		"Extra usage is required for long context requests",
		"429 Extra usage is required for 1M context",
		"This request requires more credits, or fewer max_tokens",
		"402 Payment Required",
		"insufficient credits",
	} {
		if got := trouble(message); got != credits {
			t.Errorf("trouble(%q) = %q", message, got)
		}
	}
}
