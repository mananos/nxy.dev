package shell

import (
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

func TestCompaction(t *testing.T) {
	c := &compaction{}
	c.stop() // with none under way there is nothing to stop
	if c.end() {
		t.Fatal("stopped with none under way")
	}
	c.start()
	c.stop()
	if !c.running || !c.end() || c.running {
		t.Fatal("a stop asked for is told on ending")
	}
	c.start()
	if c.end() {
		t.Fatal("another one starts without the stop of the last")
	}

	first := time.Now()
	if got := c.seen(false, first); !got.IsZero() {
		t.Fatalf("seen since %v with nothing summing up", got)
	}
	c.seen(true, first)
	if got := c.seen(true, first.Add(time.Minute)); got != first {
		t.Fatalf("seen since %v, not %v", got, first)
	}
	if got := c.seen(false, first); !got.IsZero() || !c.since.IsZero() {
		t.Fatalf("still seen since %v", got)
	}
}

func TestFinding(t *testing.T) {
	f := &finding{}
	if f.on() || f.text() != "" || f.view() != nil || f.end() {
		t.Fatal("something is searched")
	}
	f.begin()
	key := func(k input.Key, wantStep int, wantSought bool, text string) {
		t.Helper()
		step, sought := f.key(k, 40)
		if step != wantStep || sought != wantSought || f.text() != text {
			t.Fatalf("step %d, sought %v and %q, not %d, %v and %q", step, sought, f.text(), wantStep, wantSought, text)
		}
	}
	key(input.Key{Kind: input.Rune, Text: "a"}, 0, true, "a")
	key(input.Key{Kind: input.Tab}, 0, false, "a")
	key(input.Key{Kind: input.Up}, -1, false, "a")
	key(input.Key{Kind: input.Enter}, -1, false, "a")
	key(input.Key{Kind: input.Down}, 1, false, "a")
	key(input.Key{Kind: input.Paste, Text: "b\nc"}, 0, true, "ab c")
	if v := f.view(); v == nil || v.Text == "" {
		t.Fatalf("seen as %+v", v)
	}
	if !f.end() || f.on() {
		t.Fatal("not given up")
	}
}

func TestRecents(t *testing.T) {
	r := &recents{list: make([]recent, 3), chosen: 2}
	home := render.View{Width: 80, Height: 40}
	is := func(v render.View, want int) {
		t.Helper()
		if got := r.marked(v); got != want {
			t.Fatalf("%d marked, not %d", got, want)
		}
	}
	is(home, 2)
	r.chosen = 9
	is(home, 3)
	written := home
	written.Text = "hola"
	is(written, 0)
	talking := home
	talking.Chat = chat.Chat{Items: []chat.Item{{Kind: chat.KindUser, Text: "hola"}}}
	is(talking, 0)
}

func TestGitBranch(t *testing.T) {
	b := &gitBranch{}
	if !b.wanted() || b.wanted() {
		t.Fatal("one read at a time")
	}
	if again, changed := b.read("main"); !again || !changed || b.name != "main" {
		t.Fatalf("again %v, changed %v, on %q", again, changed, b.name)
	}
	if !b.wanted() {
		t.Fatal("none is under way")
	}
	if again, changed := b.read("main"); again || changed {
		t.Fatalf("again %v, changed %v", again, changed)
	}
}
