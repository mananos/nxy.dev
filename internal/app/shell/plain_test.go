package shell

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// oneShot is a conversation that says its events once it is given a message.
type oneShot struct {
	*engine
	before  chat.Chat
	events  []chat.Event
	err     error // of Send
	closed  bool  // no more records come after the events
	names   []string
	said    []string
	answers []answered
	stops   int
	records chan session.Record
}

func (o *oneShot) Snapshot() (chat.Chat, int)                        { return o.before, 0 }
func (o *oneShot) Follow(context.Context, int) <-chan session.Record { return o.records }
func (o *oneShot) Commands() ([]chat.CommandInfo, error)             { return described(o.names), nil }

func (o *oneShot) Send(text string, _ ...chat.Image) error {
	o.said = append(o.said, text)
	for i := range o.events {
		o.records <- session.Record{N: i + 1, Event: &o.events[i]}
	}
	if o.closed {
		close(o.records)
	}
	return o.err
}

func (o *oneShot) Answer(id string, a chat.Answer) error {
	o.answers = append(o.answers, answered{id, a})
	return nil
}

func (o *oneShot) Stop() chat.Pending {
	o.stops++
	return chat.Pending{}
}

type unwritable struct{}

func (unwritable) Write([]byte) (int, error) { return 0, errors.New("disco lleno") }

// TestPlainReview: without a terminal, what the review did not approve is blocked
// and the error output says why, without offering Yolo.
func TestPlainReview(t *testing.T) {
	for _, c := range []struct {
		name   string
		lang   string
		review chat.Review
		wants  []string
	}{
		{"a no", "es", chat.Review{Reason: "cambia producción y sólo pediste corregir el total."},
			[]string{"Revisión: cambia producción y sólo pediste corregir el total."}},
		{"a failure", "es", chat.Review{Reason: "el modelo no contestó en 20 s", Failed: true},
			[]string{"No se pudo revisar: el modelo no contestó en 20 s."}},
		{"in English", "en", chat.Review{Reason: "it changes production"},
			[]string{"Review: it changes production."}},
		{"a reason that gives orders", "es", chat.Review{Reason: "uno\n\x1b[31mdos " + strings.Repeat("largo ", 200) + "FIN"},
			[]string{"Revisión: uno", "dos largo", "…"}},
		{"no reason", "es", chat.Review{},
			[]string{"Revisión: no dijo por qué."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ask := chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "terraform apply", Covers: chat.CoversCommand, Review: &c.review}
			o := &oneShot{events: []chat.Event{
				{Type: chat.TurnStarted},
				{Type: chat.Question, ID: "q", Question: &ask},
				{Type: chat.Text, ID: "a", Text: "no pude"},
				{Type: chat.TurnEnded, Result: chat.Done},
			}, records: make(chan session.Record, 10)}
			var stdout, stderr bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			err := RunPlain(ctx, PlainConfig{Chat: o, Words: words.New(c.lang), Out: &stdout, Errors: &stderr, Quiet: 50 * time.Millisecond}, "hacelo")
			errs := stderr.String()
			if err != nil || ctx.Err() != nil || stdout.String() != "no pude\n" {
				t.Fatalf("%q, %q, %v", stdout.String(), errs, err)
			}
			for _, want := range append(c.wants, "terraform apply") {
				if !strings.Contains(errs, want) {
					t.Errorf("%q does not say %q", errs, want)
				}
			}
			if strings.Contains(errs, "--mode") || strings.Contains(errs, "\x1b") || strings.Contains(errs, "FIN") || strings.Count(errs, "\n") != 1 {
				t.Errorf("%q", errs)
			}
			if len(o.answers) != 1 {
				t.Fatalf("%+v", o.answers)
			}
			if a := o.answers[0].answer; a.Confirmed == nil || *a.Confirmed || a.Always {
				t.Fatalf("%+v", a)
			}
		})
	}
}

func TestPlain(t *testing.T) {
	es := words.New("es")
	started, done := chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.TurnEnded, Result: chat.Done}
	text := func(id, s string) chat.Event { return chat.Event{Type: chat.Text, ID: id, Text: s} }
	turn := func(events ...chat.Event) []chat.Event {
		return append(append([]chat.Event{started}, events...), done)
	}
	// run gives o the message and returns what was written on each side
	run := func(t *testing.T, o *oneShot, message string) (out, errs string, err error) {
		t.Helper()
		o.records = make(chan session.Record, 100)
		var stdout, stderr bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		err = RunPlain(ctx, PlainConfig{Chat: o, Words: es, Out: &stdout, Errors: &stderr, Quiet: 50 * time.Millisecond}, message)
		if ctx.Err() != nil {
			t.Fatalf("it waited for someone: %q", stderr.String())
		}
		return stdout.String(), stderr.String(), err
	}
	says := func(t *testing.T, errs string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(errs, want) {
				t.Errorf("%q does not say %q", errs, want)
			}
		}
	}

	t.Run("only the last reply, without sequences", func(t *testing.T) {
		o := &oneShot{events: turn(
			text("a", "voy a mirar"),
			chat.Event{Type: chat.ToolStarted, ID: "t", Tool: "read"},
			chat.Event{Type: chat.ToolEnded, ID: "t", Text: "contenido"},
			chat.Event{Type: chat.Notice, Level: "warning", Text: "ojo \x1b[31mcon esto"},
			text("b", "es \x1b[31mrojo\x1b[0m\x1b]0;x\a\n\tcon sangría"),
		)}
		out, errs, err := run(t, o, "hola")
		if err != nil || out != "es rojo\n\tcon sangría\n" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, "ojo con esto")
		if strings.Contains(errs, "\x1b") || len(o.said) != 1 || o.said[0] != "hola" {
			t.Fatalf("errors %q, sent %q", errs, o.said)
		}
	})

	t.Run("a permission is refused and told", func(t *testing.T) {
		o := &oneShot{events: turn(
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm -rf x"}},
			text("a", "no pude"),
		)}
		out, errs, err := run(t, o, "borrá")
		if err != nil || out != "no pude\n" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, "bash", "rm -rf x", "--mode yolo")
		if len(o.answers) != 1 {
			t.Fatalf("%+v", o.answers)
		}
		a := o.answers[0].answer
		if o.answers[0].id != "q" || a.Confirmed == nil || *a.Confirmed || a.Always || a.Value != es.Say("shell.plain.reason") {
			t.Fatalf("%+v", a)
		}
	})

	t.Run("one that names keys is not offered --no-ask", func(t *testing.T) {
		o := &oneShot{events: turn(
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "cat .env", Secret: ".env"}},
			text("a", "no"),
		)}
		_, errs, err := run(t, o, "leé")
		if err != nil || strings.Contains(errs, "--no-ask") {
			t.Fatalf("%q, %v", errs, err)
		}
		says(t, errs, "cat .env")
	})

	t.Run("one that deletes is blocked, says why and is not offered --no-ask", func(t *testing.T) {
		o := &oneShot{events: turn(
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskPermission, Title: "bash", Message: "rm -rf x", Harm: chat.HarmDelete}},
			text("a", "no"),
		)}
		_, errs, err := run(t, o, "borrá")
		if err != nil || strings.Contains(errs, "--mode") {
			t.Fatalf("%q, %v", errs, err)
		}
		says(t, errs, "rm -rf x", "Este comando borra archivos", "en ningún modo")
		if len(o.answers) != 1 {
			t.Fatalf("%+v", o.answers)
		}
		if a := o.answers[0].answer; a.Confirmed == nil || *a.Confirmed || a.Always {
			t.Fatalf("%+v", a)
		}
	})

	t.Run("each block says why, and names --mode yolo only if it would run", func(t *testing.T) {
		for _, c := range []struct {
			ask  chat.Ask
			why  string
			yolo bool
		}{
			{chat.Ask{Risk: chat.RiskPublish, Covers: chat.CoversOnce}, "publica un paquete", false},
			{chat.Ask{Risk: chat.RiskDownloaded, Covers: chat.CoversOnce}, "bajado de internet", false},
			{chat.Ask{Risk: chat.RiskOutside, Covers: chat.CoversCommand}, "fuera del proyecto", false},
			{chat.Ask{Risk: chat.RiskServer, Covers: chat.CoversCommand}, "servidor o producción", true},
			{chat.Ask{Risk: chat.RiskPush, Covers: chat.CoversCommand}, "git push", true},
			{chat.Ask{Risk: chat.RiskRebase, Covers: chat.CoversCommand}, "git rebase", true},
			{chat.Ask{Risk: chat.RiskRequest, Covers: chat.CoversCommand}, "pull request", true},
			{chat.Ask{Risk: chat.RiskUnclear, Covers: chat.CoversCommand}, "No se puede entender", true},
			{chat.Ask{Harm: chat.HarmUnknown, Covers: chat.CoversOnce}, "puede borrar archivos", true},
			{chat.Ask{Harm: chat.HarmUnknown, Risk: chat.RiskOutside, Covers: chat.CoversOnce}, "puede borrar archivos", false},
			{chat.Ask{Harm: chat.HarmDiscard, Covers: chat.CoversOnce}, "descarta trabajo", false},
			{chat.Ask{Site: "example.com", Covers: chat.CoversOnce}, "no hay a quién", false},
			{chat.Ask{Covers: chat.CoversCommand}, "no hay a quién", true},
			{chat.Ask{Site: "example.com", Covers: chat.CoversSite}, "no hay a quién", false},
		} {
			c.ask.Kind, c.ask.Title, c.ask.Message = chat.AskPermission, "bash", "algo"
			o := &oneShot{events: turn(chat.Event{Type: chat.Question, ID: "q", Question: &c.ask}, text("a", "no"))}
			_, errs, err := run(t, o, "hacelo")
			if err != nil || strings.Contains(errs, "--mode yolo") != c.yolo || strings.Contains(errs, "--no-ask") {
				t.Errorf("%+v: %q, %v", c.ask, errs, err)
			}
			says(t, errs, "algo", c.why)
		}
	})

	t.Run("a question is cancelled and told", func(t *testing.T) {
		o := &oneShot{events: turn(
			chat.Event{Type: chat.Question, ID: "q", Question: &chat.Ask{Kind: chat.AskSelect, Title: "¿qué color?", Options: []string{"rojo"}}},
			text("a", "ninguno"),
		)}
		_, errs, err := run(t, o, "pintá")
		if err != nil || len(o.answers) != 1 || !o.answers[0].answer.Cancelled {
			t.Fatalf("%+v, %v", o.answers, err)
		}
		says(t, errs, "¿qué color?")
	})

	t.Run("a retry is told", func(t *testing.T) {
		o := &oneShot{events: turn(
			chat.Event{Type: chat.Retry, Retry: &chat.Attempt{Number: 1, Max: 3, Trouble: chat.TroubleServer}},
			chat.Event{Type: chat.Retry},
			text("a", "ya"),
		)}
		out, errs, err := run(t, o, "hola")
		if err != nil || out != "ya\n" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, "Reintento 1 de 3")
	})

	t.Run("a failed turn", func(t *testing.T) {
		o := &oneShot{events: []chat.Event{started, text("a", "a medias"),
			{Type: chat.TurnEnded, Result: chat.Failed, Text: "se rompió", Trouble: chat.TroubleServer}}}
		out, errs, err := run(t, o, "hola")
		if err == nil || out != "" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, "se rompió", es.Say("shell.trouble.server"))
	})

	t.Run("a stopped turn", func(t *testing.T) {
		o := &oneShot{events: []chat.Event{started, text("a", "a medias"), {Type: chat.TurnEnded, Result: chat.Stopped}}}
		out, errs, err := run(t, o, "hola")
		if err == nil || out != "" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, es.Say("shell.turn.stopped"))
	})

	t.Run("a rejected message is told once", func(t *testing.T) {
		no := &chat.Problem{Trouble: chat.TroubleLimit, Err: errors.New("429")}
		o := &oneShot{events: []chat.Event{{Type: chat.Notice, Level: "error", Text: "429", Trouble: chat.TroubleLimit}}, err: no}
		for range 20 { // the notice and the failure come in any order
			o.said = nil
			out, errs, err := run(t, o, "hola")
			if err == nil || out != "" || strings.Count(errs, "429") != 1 {
				t.Fatalf("%q, %q, %v", out, errs, err)
			}
		}
	})

	t.Run("no more records before the end", func(t *testing.T) {
		o := &oneShot{events: []chat.Event{started, text("a", "a medias")}, closed: true}
		out, errs, err := run(t, o, "hola")
		if err == nil || out != "" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, es.Say("shell.unsaved"))
	})

	t.Run("a turn without an answer is not the one of before", func(t *testing.T) {
		before := chat.Chat{Items: []chat.Item{{Kind: chat.KindText, Text: "lo de antes"}}}
		o := &oneShot{before: before, events: turn()}
		out, errs, err := run(t, o, "hola")
		if err == nil || out != "" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, es.Say("shell.plain.no_reply"))
	})

	t.Run("a message that starts no turn does not wait for ever", func(t *testing.T) {
		out, errs, err := run(t, &oneShot{}, "hola")
		if err == nil || out != "" {
			t.Fatalf("%q, %v", out, err)
		}
		says(t, errs, es.Say("shell.plain.no_reply"))
	})

	t.Run("commands of the shell and unknown ones are not sent", func(t *testing.T) {
		for _, message := range []string{"/model x", "/exit", "/nada"} {
			o := &oneShot{names: []string{"otra"}}
			out, errs, err := run(t, o, message)
			if err == nil || out != "" || len(o.said) != 0 {
				t.Fatalf("%q: %q, %v, sent %q", message, out, err, o.said)
			}
			says(t, errs, strings.Fields(message)[0])
		}
		o := &oneShot{names: []string{"otra"}, events: turn(text("a", "sí"))}
		if out, _, err := run(t, o, "/otra"); err != nil || out != "sí\n" {
			t.Fatalf("%q, %v", out, err)
		}
	})

	t.Run("an output that cannot be written", func(t *testing.T) {
		o := &oneShot{events: turn(text("a", "hola")), records: make(chan session.Record, 10)}
		var errs bytes.Buffer
		err := RunPlain(context.Background(), PlainConfig{Chat: o, Words: es, Out: unwritable{}, Errors: &errs}, "hola")
		if err == nil {
			t.Fatal("no error")
		}
		says(t, errs.String(), "disco lleno")
	})

	t.Run("a cancelled one is stopped", func(t *testing.T) {
		o := &oneShot{records: make(chan session.Record)}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var out, errs bytes.Buffer
		err := RunPlain(ctx, PlainConfig{Chat: o, Words: es, Out: &out, Errors: &errs}, "hola")
		if err == nil || o.stops != 1 || out.Len() != 0 {
			t.Fatalf("%v, %d stops, %q", err, o.stops, out.String())
		}
	})

	t.Run("a failure says only what can be done without a terminal", func(t *testing.T) {
		troubles := []chat.Trouble{chat.TroubleLimit, chat.TroubleLogin, chat.TroubleServer, chat.TroubleCut, chat.TroubleTooLong, "otro"}
		for _, lang := range []string{"es", "en"} {
			said := words.New(lang)
			for _, trouble := range troubles {
				failed := &oneShot{events: []chat.Event{started, {Type: chat.TurnEnded, Result: chat.Failed, Text: "se rompió", Trouble: trouble}}}
				refused := &oneShot{err: &chat.Problem{Trouble: trouble, Err: errors.New("se rompió")}}
				for _, o := range []*oneShot{failed, refused} {
					o.records = make(chan session.Record, 10)
					var out, errs bytes.Buffer
					if err := RunPlain(context.Background(), PlainConfig{Chat: o, Words: said, Out: &out, Errors: &errs, Quiet: time.Second}, "hola"); err == nil {
						t.Fatalf("%s %s: no error", lang, trouble)
					}
					got := errs.String()
					for _, no := range []string{"Ctrl+R", "/model", "/login", "/exit", "/help", "/sessions"} {
						// /login is of the shell: it is named only to open it in a terminal
						if no == "/login" && trouble == chat.TroubleLogin && strings.Contains(got, "terminal") {
							continue
						}
						if strings.Contains(got, no) {
							t.Errorf("%s %s names %s: %q", lang, trouble, no, got)
						}
					}
					if strings.Contains(got, "/compact") != (trouble == chat.TroubleTooLong) ||
						trouble == chat.TroubleTooLong && !strings.Contains(got, "terminal") {
						t.Errorf("%s %s: %q", lang, trouble, got)
					}
					if len(strings.Split(strings.TrimSpace(got), "\n")) < 2 {
						t.Errorf("%s %s does not say what to do: %q", lang, trouble, got)
					}
				}
			}
		}
	})
}
