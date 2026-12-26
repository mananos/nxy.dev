package shell

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// the header follows a branch that is changed outside the shell
func TestShellBranch(t *testing.T) {
	var branch atomic.Value
	branch.Store("main")
	w := &world{t: t, screen: &screen{input: make(chan []byte)}, engine: &engine{}, done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		w.done <- Run(ctx, Config{Screen: w.screen, Chat: w.engine, Words: words.New("es"), NoColor: true,
			Project: "tienda", Branch: func() string { return branch.Load().(string) }})
	}()
	w.sees("tienda  ·  main")
	branch.Store("otra")
	w.sees("tienda  ·  otra")
}

// a branch asked for while one is read is read again after it, and drawn only if
// it changed
func TestShellBranchAgain(t *testing.T) {
	var reads atomic.Int32
	calls, reply := make(chan struct{}, 10), make(chan string)
	w := startWith(t, newEngine(), Config{Project: "tienda", Branch: func() string {
		if reads.Add(1) == 1 {
			return "main" // for the first screen
		}
		calls <- struct{}{}
		return <-reply
	}})
	read := func() {
		t.Helper()
		select {
		case <-calls:
		case <-time.After(wait):
			t.Fatal("the branch is not read")
		}
	}
	answer := func(branch string) {
		t.Helper()
		select {
		case reply <- branch:
		case <-time.After(wait):
			t.Fatal("no read waits")
		}
	}
	written := func() int {
		time.Sleep(100 * time.Millisecond)
		w.screen.mu.Lock()
		defer w.screen.mu.Unlock()
		return len(w.screen.out)
	}
	tool := chat.Event{Type: chat.ToolEnded, ID: "x"} // it may have changed branch

	w.sees("tienda  ·  main")
	w.happen(tool)
	read()
	// the last one is only taken once the ones before are done with
	w.happen(tool, tool)
	before := written()
	answer("main")
	read() // the one asked for meanwhile
	if after := written(); after != before {
		t.Fatalf("drawn without a change:\n%s", w.frame())
	}
	answer("otra")
	w.sees("tienda  ·  otra")
}
