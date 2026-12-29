package pi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// fakeStep is one of the steps the fake runs, all in one turn: it asks
// permission for it and, if let, ends it with that output.
type fakeStep struct {
	Tool   string          `json:"tool"`
	Input  json.RawMessage `json:"input"`
	Out    string          `json:"out"`
	Failed bool            `json:"failed"`
	// File is where Pi left the whole output of a command it cut.
	File string `json:"file,omitempty"`
}

func step(tool, input, out string, failed bool) fakeStep {
	return fakeStep{Tool: tool, Input: json.RawMessage(input), Out: out, Failed: failed}
}

// run sends the steps, which the fake runs in one turn.
func (c *client) run(steps ...fakeStep) {
	c.t.Helper()
	b, err := json.Marshal(steps)
	if err != nil {
		c.t.Fatal(err)
	}
	c.send("pasos " + string(b))
}

// stuckAsked waits for the next question, which has to be that of a step that
// repeats.
func (c *client) stuckAsked() chat.Ask {
	c.t.Helper()
	c.until(ofType(chat.Question))
	q := c.question(c.lastQuestion()).Question
	if q.Kind != chat.AskStuck {
		c.t.Fatalf("question = %+v", q)
	}
	return *q
}

// last is the last verdict the extension got.
func (c *client) lastVerdict() (v verdict) {
	c.t.Helper()
	all := c.verdicts()
	if len(all) == 0 || json.Unmarshal([]byte(all[len(all)-1]), &v) != nil {
		c.t.Fatalf("verdicts = %q", all)
	}
	return v
}

func TestStuck(t *testing.T) {
	yes := true
	const test = `{"command":"go test ./src/carrito/"}`
	fail := step("bash", test, "FAIL", true)
	edit := step("edit", `{"path":"a"}`, "hecho", false)
	look := step("bash", ls, "a.go", false)

	// quiet runs the steps and expects no question
	quiet := func(t *testing.T, steps ...fakeStep) {
		t.Helper()
		c := open(t, Options{Mode: chat.ModeYolo})
		c.run(steps...)
		c.turn()
		if n := c.count(chat.Question); n != 0 {
			t.Errorf("%d questions: %+v", n, c.events)
		}
	}

	t.Run("the fourth try after three equal failures asks, with edits between and with --no-ask", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		c.run(fail, edit, fail, edit, fail, fail)
		q := c.stuckAsked()
		if q.Times != 3 || !q.Failed || q.Title != "bash" || q.Message != "go test ./src/carrito/" || q.Tool != "llamada-6" {
			t.Errorf("question = %+v", q)
		}
		if n := len(c.verdicts()); n != 5 {
			t.Fatalf("the fourth one ran: %d verdicts", n)
		}
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
		c.turn()
		if v := c.lastVerdict(); !v.Allow || c.count(chat.Question) != 1 {
			t.Errorf("verdict = %+v, %d questions", v, c.count(chat.Question))
		}
	})

	t.Run("three equal results in a row ask", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		c.run(look, look, look, look)
		if q := c.stuckAsked(); q.Times != 3 || q.Failed {
			t.Errorf("question = %+v", q)
		}
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
		c.turn()
	})

	t.Run("what does not count", func(t *testing.T) {
		t.Run("another step between equal results", func(t *testing.T) { quiet(t, look, look, edit, look, look) })
		t.Run("results that differ", func(t *testing.T) {
			quiet(t, step("bash", test, "FAIL a", true), step("bash", test, "FAIL b", true), step("bash", test, "FAIL c", true), fail)
		})
		t.Run("a success between failures", func(t *testing.T) {
			quiet(t, fail, fail, step("bash", test, "ok", false), fail, fail)
		})
		t.Run("another input", func(t *testing.T) {
			quiet(t, fail, fail, fail, step("bash", `{"command":"go test ./..."}`, "FAIL", true))
		})
		t.Run("what nxy blocked", func(t *testing.T) {
			env := step("read", `{"path":".env"}`, "", true)
			quiet(t, env, env, env, env)
		})
		t.Run("steps of another turn", func(t *testing.T) {
			c := open(t, Options{Mode: chat.ModeYolo})
			c.run(fail, fail, fail)
			c.turn()
			c.run(fail)
			c.turn()
			if n := c.count(chat.Question); n != 0 {
				t.Errorf("%d questions", n)
			}
		})
	})

	t.Run("times and dates are no difference", func(t *testing.T) {
		for _, outputs := range [][]string{
			{"(0.00s)\nFAIL 0.123s", "(0.01s)\nFAIL 1m2.5s", "(12ms)\nFAIL 1h2m3s"},
			{"(3 s)\nFAIL 7µs", "(4 seconds)\nFAIL 2 min", "(8s)\nFAIL 9.9s"},
			{"2026-12-26T10:00:01.5Z", "2027/01/02 08:15:00", "2027-01-03T09:00:00-03:00"},
			{"at 10:00:01 log /tmp/pi-bash-0a1b.log", "at 11:22:33 log /tmp/pi-bash-9f8e.log", "at 9:00:00 log /tmp/pi-bash-77.log"},
		} {
			var steps []fakeStep
			for _, out := range outputs {
				steps = append(steps, step("bash", test, out, true))
			}
			c := open(t, Options{Mode: chat.ModeYolo})
			c.run(append(steps, fail)...)
			if q := c.stuckAsked(); q.Times != 3 {
				t.Errorf("%q: question = %+v", outputs, q)
			}
			c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
			c.turn()
		}
	})

	t.Run("yes goes on to the permission of every time", func(t *testing.T) {
		c := open(t, Options{})
		c.run(fail, fail, fail, fail)
		for range 3 {
			c.until(ofType(chat.Question))
			c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
		}
		c.stuckAsked()
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
		c.until(ofType(chat.Question))
		if q := c.question(c.lastQuestion()).Question; q.Kind != chat.AskPermission || q.Message != "go test ./src/carrito/" {
			t.Fatalf("question = %+v", q)
		}
		c.answer(c.lastQuestion(), chat.Answer{Confirmed: &yes})
		c.turn()
		if v := c.lastVerdict(); !v.Allow {
			t.Errorf("verdict = %+v", v)
		}
	})

	t.Run("what was written blocks it and reaches the model", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		c.run(fail, fail, fail, fail, fail)
		c.stuckAsked()
		c.answer(c.lastQuestion(), chat.Answer{Value: "probá con -v"})
		c.turn()
		// the fifth one starts the count again
		if n := c.count(chat.Question); n != 1 {
			t.Errorf("%d questions", n)
		}
		all := c.verdicts()
		if len(all) != 5 || !strings.Contains(all[3], "probá con -v") || !strings.Contains(all[3], `"allow":false`) || all[4] != allowed {
			t.Errorf("verdicts = %q", all)
		}
	})

	t.Run("cancelled it is blocked, says it repeated and asks again", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		c.run(fail, fail, fail, fail, fail)
		for range 2 {
			// the try that was held is no try
			if q := c.stuckAsked(); q.Times != 3 {
				t.Errorf("question = %+v", q)
			}
			c.answer(c.lastQuestion(), chat.Answer{Cancelled: true})
		}
		c.turn()
		all := c.verdicts()
		if len(all) != 5 || slices.Contains(all[3:], allowed) || !strings.Contains(all[4], "repetías") {
			t.Errorf("verdicts = %q", all)
		}
	})

	t.Run("a stop blocks it", func(t *testing.T) {
		c := open(t, Options{Mode: chat.ModeYolo})
		c.run(fail, fail, fail, fail)
		c.stuckAsked()
		c.s.Stop()
		c.turn()
		if v := c.lastVerdict(); v.Allow || !strings.Contains(v.Reason, "repetías") {
			t.Errorf("verdict = %+v", v)
		}
	})
}
