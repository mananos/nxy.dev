package pi

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// shortGrace is what the scenarios that end in a kill wait for Pi to settle.
const shortGrace = time.Second

// stop calls Stop, which must return in time without anybody reading events.
func (c *client) stop() chat.Pending {
	c.t.Helper()
	got := make(chan chat.Pending, 1)
	go func() { got <- c.s.Stop() }()
	select {
	case q := <-got:
		return q
	case <-time.After(testWait):
		c.t.Fatal("Stop did not return")
		return chat.Pending{}
	}
}

// sendAside calls Send and waits for the fake to have received the message.
func (c *client) sendAside(text string) <-chan error {
	c.t.Helper()
	got := make(chan error, 1)
	go func() { got <- c.s.Send(text) }()
	c.logged(func(e fakeEntry) bool { return e.Message == text })
	return got
}

func (c *client) logged(match func(fakeEntry) bool) fakeEntry {
	c.t.Helper()
	for end := time.Now().Add(testWait); ; time.Sleep(10 * time.Millisecond) {
		all := c.received()
		if i := slices.IndexFunc(all, match); i >= 0 {
			return all[i]
		}
		if time.Now().After(end) {
			c.t.Fatalf("not logged: %+v", all)
		}
	}
}

func (c *client) commands(kind string) int {
	n := 0
	for _, e := range c.received() {
		if e.Type == kind {
			n++
		}
	}
	return n
}

// stopped reads up to the end of the turn, which must be stopped.
func (c *client) stopped() {
	c.t.Helper()
	c.until(ofType(chat.TurnEnded))
	if c.chat.Turn.Running || c.chat.Turn.Result != chat.Stopped || c.count(chat.TurnEnded) != 1 {
		c.t.Errorf("turn = %+v, events = %+v", c.chat.Turn, c.events)
	}
}

// goesOn sends another message, which must be answered in the same session by
// the given number of launches.
func (c *client) goesOn(launches int) {
	c.t.Helper()
	c.send("seguimos")
	c.events = nil
	c.until(ofType(chat.TurnEnded))
	if c.chat.Turn.Result != chat.Done {
		c.t.Errorf("turn = %+v", c.chat.Turn)
	}
	got := c.launches()
	if len(got) != launches {
		c.t.Fatalf("launches = %q", got)
	}
	if launches > 1 {
		want := []string{"--mode", "rpc", "--model", "anthropic/opus", "--thinking", "high", "--session", "/sesiones/uno.jsonl"}
		if !reflect.DeepEqual(got[launches-1], want) {
			c.t.Errorf("relaunch = %q", got[launches-1])
		}
	}
}

func wantQueue(t *testing.T, got chat.Pending) {
	t.Helper()
	if !reflect.DeepEqual(got.Steering, []string{"pendiente"}) || len(got.FollowUp) != 0 {
		t.Errorf("queue = %+v", got)
	}
}

func queued(e chat.Event) bool { return e.Type == chat.Queue }

func TestStop(t *testing.T) {
	t.Run("an obedient abort", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.send("obediente")
		c.until(queued)
		wantQueue(t, c.stop())
		c.stopped()
		c.goesOn(1)
	})

	t.Run("a Pi that does not read is killed with its grandchild", func(t *testing.T) {
		c := open(t, Options{grace: shortGrace})
		c.send("colgado")
		c.until(queued)
		pid, err := strconv.Atoi(c.logged(func(e fakeEntry) bool { return e.Type == "nieto" }).ID)
		if err != nil || !pidAlive(pid) {
			t.Fatalf("grandchild %d: %v", pid, err)
		}
		wantQueue(t, c.stop())
		for end := time.Now().Add(testWait); pidAlive(pid); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("grandchild %d is alive", pid)
			}
		}
		c.stopped()
		if len(c.chat.Queue.Steering) != 0 {
			t.Errorf("queue left = %+v", c.chat.Queue)
		}
		c.goesOn(2)
	})

	t.Run("an abort answered without settling, asked twice", func(t *testing.T) {
		c := open(t, Options{grace: shortGrace})
		c.send("sin asentarse")
		c.until(queued)
		other := make(chan chat.Pending, 1)
		go func() { other <- c.s.Stop() }()
		wantQueue(t, c.stop())
		wantQueue(t, <-other)
		if c.commands("abort") != 1 || c.commands("clear_queue") != 1 {
			t.Errorf("commands = %+v", c.received())
		}
		c.stopped()
		c.goesOn(2)
	})

	t.Run("a message sent while stopping goes after it", func(t *testing.T) {
		c := open(t, Options{grace: shortGrace})
		c.send("sin asentarse")
		c.until(queued)
		done := make(chan chat.Pending, 1)
		go func() { done <- c.s.Stop() }()
		c.logged(func(e fakeEntry) bool { return e.Type == "abort" })
		c.send("seguimos")
		wantQueue(t, <-done)
		c.until(ofType(chat.TurnEnded))
		c.until(ofType(chat.TurnEnded))
		c.wantTurn(chat.Done, "sin asentarse", "seguimos", "hola")
		if len(c.launches()) != 2 {
			t.Errorf("launches = %q", c.launches())
		}
	})

	t.Run("a turn that starts late is aborted again", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		sent := c.sendAside("tardío")
		c.stop()
		if err := <-sent; err != nil {
			t.Fatalf("Send: %v", err)
		}
		if n := c.commands("abort"); n != 2 {
			t.Errorf("aborts = %d", n)
		}
		c.stopped()
		c.goesOn(1)
	})

	t.Run("a message Pi never answers", func(t *testing.T) {
		c := open(t, Options{grace: shortGrace})
		sent := c.sendAside("mudo")
		c.stop()
		if err := <-sent; !errors.Is(err, ErrStopped) {
			t.Fatalf("err = %v", err)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		if len(c.launches()) != 2 || c.chat.Turn.Result != chat.Done {
			t.Errorf("events = %+v", c.events)
		}
	})

	t.Run("Pi leaves while it is stopped", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		c.send("se va")
		c.until(queued)
		wantQueue(t, c.stop())
		c.stopped()
		c.goesOn(2)
	})

	t.Run("with nothing going on it does nothing", func(t *testing.T) {
		c := open(t, Options{grace: testWait})
		if q := c.stop(); len(q.Steering)+len(q.FollowUp) != 0 {
			t.Errorf("queue = %+v", q)
		}
		c.send("hola")
		c.until(ofType(chat.TurnEnded))
		c.stop()
		if c.commands("abort")+c.commands("clear_queue") != 0 {
			t.Errorf("commands = %+v", c.received())
		}
		if err := c.s.Close(); err != nil {
			t.Fatal(err)
		}
		c.stop()
	})
}
