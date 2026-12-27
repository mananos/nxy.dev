package shell

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func stuckStep(id string) chat.Event {
	return question(id, chat.Ask{Kind: chat.AskStuck, Title: "bash", Message: "go test ./x", Times: 3, Failed: true})
}

func TestStuck(t *testing.T) {
	// asked is a shell with the question of a step that repeats on the screen
	asked := func(t *testing.T) *world {
		t.Helper()
		w := start(t)
		w.happen(chat.Event{Type: chat.TurnStarted}, stuckStep("1"))
		w.sees("Se trabó", "go test ./x", "› Decirle qué probar", "Que siga intentando", "Dejarlo acá")
		return w
	}

	t.Run("what to try is written and does not go empty", func(t *testing.T) {
		w := asked(t)
		w.type_("\r")
		w.sees("Escribí qué querés que pruebe")
		w.type_("\r  \r")
		w.noAnswer()
		w.type_("con -v\r")
		w.answers("1", chat.Answer{Value: "con -v"})
		w.nothingSent()
	})

	t.Run("keep trying", func(t *testing.T) {
		w := asked(t)
		w.type_(down + "\r")
		w.answers("1", chat.Answer{Confirmed: yes(true)})
	})

	t.Run("leaving it here stops like Esc", func(t *testing.T) {
		w := asked(t)
		w.type_(down + down + "\r")
		w.asked()
		w.noAnswer() // the stop cancels it, not an answer
		w.engine.stopped <- chat.Pending{}
	})

	t.Run("without a terminal it is blocked and told", func(t *testing.T) {
		step := stuckStep("q")
		o := &oneShot{events: []chat.Event{
			{Type: chat.TurnStarted}, step, {Type: chat.Text, ID: "a", Text: "no pude"}, {Type: chat.TurnEnded, Result: chat.Done},
		}}
		o.records = make(chan session.Record, 10)
		var out, errs bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		err := RunPlain(ctx, PlainConfig{Chat: o, Words: words.New("es"), Out: &out, Errors: &errs, Quiet: 50 * time.Millisecond}, "probá")
		if err != nil || out.String() != "no pude\n" || ctx.Err() != nil {
			t.Fatalf("%q, %v", out.String(), err)
		}
		for _, want := range []string{"Bloqueado", "go test ./x", "Corrió 3 veces lo mismo y falló igual"} {
			if !strings.Contains(errs.String(), want) {
				t.Errorf("%q does not say %q", errs.String(), want)
			}
		}
		if len(o.answers) != 1 || o.answers[0].id != "q" || !o.answers[0].answer.Cancelled {
			t.Errorf("answers = %+v", o.answers)
		}
	})
}
