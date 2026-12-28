package shell

import (
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestNotices(t *testing.T) {
	is := func(t *testing.T, n *notices, want string) {
		t.Helper()
		if n.text != want {
			t.Fatalf("%q, not %q", n.text, want)
		}
	}

	t.Run("what takes the place of a hint calls off its wait", func(t *testing.T) {
		n, offs := &notices{}, 0
		n.keep("uno")
		n.fades(func() { offs++ })
		n.keep("dos")
		is(t, n, "dos")
		if offs != 1 {
			t.Fatalf("%d waits called off", offs)
		}
		n.keep("") // one that stays has none
		if offs != 1 {
			t.Fatalf("%d waits called off", offs)
		}
		is(t, n, "")
	})

	asked := chat.Item{Kind: chat.KindUser, Text: "hola"}
	told := chat.Item{Kind: chat.KindNotice, Level: "error", Text: "sin red"}
	conversation := func(items ...chat.Item) chat.Chat { return chat.Chat{Items: items} }

	t.Run("what the conversation says too goes", func(t *testing.T) {
		n := &notices{}
		n.keep("no se pudo: sin red")
		n.echoes("sin red", "")
		n.hush(conversation(asked))
		is(t, n, "no se pudo: sin red")
		n.hush(conversation(told, asked)) // of the message before
		is(t, n, "no se pudo: sin red")
		n.hush(conversation(asked, told))
		is(t, n, "")
	})

	t.Run("what is left of it stays, also with a failed turn", func(t *testing.T) {
		n := &notices{}
		n.keep("sin red: volvió a la caja")
		n.echoes("sin red", "volvió a la caja")
		c := conversation(asked)
		c.Turn.Result, c.Turn.Error = chat.Failed, "sin red"
		n.hush(c)
		is(t, n, "volvió a la caja")
	})

	t.Run("a notice that only names it is enough if asked", func(t *testing.T) {
		long := chat.Item{Kind: chat.KindNotice, Level: "error", Text: "no anda alfa/uno"}
		n := &notices{}
		n.keep("falta alfa/uno")
		n.echoes("alfa/uno", "")
		n.hush(conversation(long))
		is(t, n, "falta alfa/uno")
		n.namedBy("alfa/uno")
		n.hush(conversation(long))
		is(t, n, "")
	})

	t.Run("another hint has no echo", func(t *testing.T) {
		n := &notices{}
		n.keep("sin red")
		n.echoes("sin red", "")
		n.keep("abriendo")
		n.hush(conversation(told))
		is(t, n, "abriendo")
	})

	said := words.New("es")
	looks := func(t *testing.T, a *alerts, now goingOn, key string, sound ring) {
		t.Helper()
		now.said, now.project = said, "nxy.dev"
		want := said.Say("shell.title."+key, "project", "nxy.dev")
		if got, sounds := a.look(now); got != want || sounds != sound {
			t.Fatalf("%q with sound %v, not %q with %v", got, sounds, want, sound)
		}
	}
	turn := goingOn{running: true, turn: true}
	question := goingOn{running: true, turn: true, waiting: true, question: "q"}

	t.Run("a sound for each question and each end", func(t *testing.T) {
		a := &alerts{}
		looks(t, a, goingOn{}, "idle", ringNone)
		looks(t, a, goingOn{unanswered: true}, "working", ringNone)
		looks(t, a, turn, "working", ringNone)
		looks(t, a, question, "waiting", ringWaiting)
		looks(t, a, question, "waiting", ringNone)
		looks(t, a, turn, "working", ringNone)
		looks(t, a, goingOn{}, "done", ringDone)
		looks(t, a, goingOn{}, "done", ringNone)
		a.another()
		looks(t, a, goingOn{}, "idle", ringNone)
		looks(t, a, question, "waiting", ringWaiting)
	})

	t.Run("a turn that failed is told, not a summing up", func(t *testing.T) {
		a := &alerts{}
		looks(t, a, turn, "working", ringNone)
		looks(t, a, goingOn{failed: true}, "failed", ringFailed)
		looks(t, a, goingOn{running: true, failed: true}, "working", ringNone)
		looks(t, a, goingOn{failed: true}, "done", ringDone)
	})

	t.Run("no sound for what the person stopped, muted or with a key just typed", func(t *testing.T) {
		a := &alerts{}
		looks(t, a, turn, "working", ringNone)
		looks(t, a, goingOn{running: true, turn: true, stopping: true}, "working", ringNone)
		looks(t, a, goingOn{}, "done", ringNone)
		looks(t, a, turn, "working", ringNone)
		looks(t, a, goingOn{mute: true}, "done", ringNone)
		a.touched = time.Now()
		looks(t, a, turn, "working", ringNone)
		looks(t, a, goingOn{away: time.Hour}, "done", ringNone)
	})

	t.Run("each title is written once", func(t *testing.T) {
		a := &alerts{}
		if !a.writes("uno") || a.writes("uno") || !a.writes("dos") {
			t.Fatal("only a new one")
		}
		a.another()
		if a.writes("dos") {
			t.Fatal("the window keeps it with another conversation")
		}
	})
}
