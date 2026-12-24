package shell

import (
	"context"
	"sync/atomic"
	"testing"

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
	w.sees("tienda   rama   main")
	branch.Store("otra")
	w.sees("tienda   rama   otra")
}
