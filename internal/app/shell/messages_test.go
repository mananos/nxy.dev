package shell

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

func TestMessages(t *testing.T) {
	said := func(texts ...string) *outbox {
		q := &outbox{}
		for _, text := range texts {
			q.add(input.Draft{Text: text}, false)
		}
		return q
	}
	now := time.Now()
	user := func(text string) chat.Chat {
		return chat.Chat{Items: []chat.Item{{Kind: chat.KindUser, Text: text}}}
	}
	same := func(t *testing.T, what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %q, not %q", what, got, want)
		}
	}

	t.Run("one at a time, in order", func(t *testing.T) {
		q := said("uno")
		q.add(input.Draft{Text: "dos"}, true)
		q.add(input.Draft{Text: "tres"}, false)
		m := q.next(4, now)
		if m == nil || m.draft.Text != "uno" || m.items != 4 || !m.at.Equal(now) {
			t.Fatalf("first: %+v", m)
		}
		if q.next(4, now) != nil {
			t.Fatal("another one while the first is on its way")
		}
		queue := q.queued(chat.Chat{}, chat.Pending{Steering: []string{"del motor"}})
		same(t, "steering", queue.Steering, "del motor", "uno", "tres")
		same(t, "follow up", queue.FollowUp, "dos")
		// the engine has it: it is not added to what the engine already tells
		has := chat.Chat{Queue: chat.Pending{Steering: []string{"uno"}}}
		queue = q.queued(has, has.Queue)
		same(t, "steering", queue.Steering, "uno", "tres")
		if back, _ := q.delivered(nil); back != nil {
			t.Fatalf("back: %+v", back)
		}
		if m := q.next(4, now); m == nil || m.draft.Text != "dos" || !m.later {
			t.Fatalf("second: %+v", m)
		}
	})

	t.Run("a stop with one on its way", func(t *testing.T) {
		q := said("uno", "dos")
		q.expect(q.next(0, now), false)
		if !q.stop() || q.stop() {
			t.Fatal("only the first stop counts")
		}
		if q.showing() || !q.pending() || !q.noRetry() {
			t.Fatal("stopping: nothing is shown ahead, and something is going on")
		}
		q.add(input.Draft{Text: "tres"}, false)
		if q.next(0, now) != nil {
			t.Fatal("sent while stopping")
		}
		if _, ok := q.settle(); ok {
			t.Fatal("settled before the engine stopped")
		}
		q.stoppedWith(chat.Pending{Steering: []string{"a"}, FollowUp: []string{"b"}})
		if _, ok := q.settle(); ok {
			t.Fatal("settled before Send returned")
		}
		if back, wait := q.delivered(errors.New("stopped")); back != nil || wait {
			t.Fatalf("a stopped one is not a failure: %+v %v", back, wait)
		}
		back, ok := q.settle()
		if !ok {
			t.Fatal("not settled")
		}
		same(t, "back to the box", texts(back), "a", "b", "uno", "dos")
		if m := q.next(0, now); m == nil || m.draft.Text != "tres" {
			t.Fatalf("what was written while stopping: %+v", m)
		}
	})

	t.Run("a failure goes back to the box", func(t *testing.T) {
		q := said("uno", "dos")
		q.expect(q.next(0, now), false)
		back, _ := q.delivered(errors.New("boom"))
		same(t, "back", texts(back), "uno", "dos")
		if q.showing() || q.pending() || !q.noRetry() || q.unreject() != nil {
			t.Fatal("nothing is left but not to try again")
		}
		q.recorded(chat.TurnStarted)
		if q.noRetry() {
			t.Fatal("a turn starts: it can be tried again")
		}

		q = said("uno", "dos")
		q.next(0, now)
		q.delivered(&chat.Problem{Trouble: chat.TroubleLogin})
		if got := strings.Join(texts(q.unreject()), "\n"); got != "uno\ndos" || q.unreject() != nil {
			t.Fatalf("rejected for the login: %q", got)
		}
	})

	t.Run("when it is no longer waited for", func(t *testing.T) {
		shown := func(text string) (*outbox, *message) {
			q := said(text)
			m := q.next(0, now)
			q.expect(m, false)
			return q, m
		}
		q, _ := shown("uno")
		if d, at, ok := q.sent(chat.Chat{}); !ok || d.Text != "uno" || !at.Equal(now) {
			t.Fatalf("not shown ahead: %q %v", d.Text, ok)
		}
		if _, _, ok := q.sent(user("uno")); ok {
			t.Fatal("shown twice")
		}
		if _, wait := q.delivered(nil); !wait || !q.showing() {
			t.Fatal("taken: waited for, but not for long")
		}
		off := false
		q.awaiting(func() { off = true })
		q.land(chat.Chat{})
		if !q.showing() || off {
			t.Fatal("given up with nothing in the conversation")
		}
		q.land(user("otro")) // the engine may not write it as it was given
		if q.showing() || !off {
			t.Fatal("still waited for")
		}

		q, m := shown("/x")
		m.command = true
		if _, wait := q.delivered(nil); wait || q.showing() {
			t.Fatal("a command may leave nothing: it is not waited for")
		}

		q, _ = shown("uno")
		q.recorded(chat.TurnEnded)
		if !q.showing() {
			t.Fatal("the turn that ended is not of the one on its way")
		}
		q.delivered(nil)
		q.recorded(chat.TurnEnded)
		if q.showing() {
			t.Fatal("a turn ended without it")
		}

		q, _ = shown("/nada")
		if got := q.drop().Text; got != "/nada" || q.showing() || q.pending() {
			t.Fatalf("dropped: %q", got)
		}

		q = said("uno")
		q.expect(q.next(0, now), true)
		if q.showing() || !q.unanswered() {
			t.Fatal("with a turn running it is not shown ahead")
		}
	})
}
