package shell

import (
	"errors"
	"slices"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

func TestClipboard(t *testing.T) {
	enter := input.Key{Kind: input.Enter}
	rune_ := input.Key{Kind: input.Rune, Text: "x"}
	kinds := func(keys []input.Key) (out []input.Kind) {
		for _, k := range keys {
			out = append(out, k.Kind)
		}
		return out
	}

	t.Run("without a read no key waits", func(t *testing.T) {
		c := &clipboard{}
		if c.waits(enter) || c.waits(input.Key{Kind: input.Esc}) {
			t.Fatal("there is none")
		}
	})

	t.Run("keys wait, and go after what was pasted", func(t *testing.T) {
		c := &clipboard{}
		of := c.begin("")
		if !c.waits(rune_) || !c.waits(enter) {
			t.Fatal("they wait")
		}
		keys, empty, ok := c.ended(of, "", "hola", nil)
		if !ok || empty || !slices.Equal(kinds(keys), []input.Kind{input.Paste, input.Rune, input.Enter}) || keys[0].Text != "hola" {
			t.Fatalf("%+v, empty %v, ok %v", keys, empty, ok)
		}
		if c.waits(enter) {
			t.Fatal("it ended")
		}
	})

	t.Run("with nothing pasted an Enter is dropped", func(t *testing.T) {
		for name, of := range map[string]struct {
			err   error
			empty bool
		}{"empty": {nil, true}, "failed": {errors.New("no"), false}} {
			c := &clipboard{}
			p := c.begin("")
			c.waits(enter)
			c.waits(rune_)
			c.waits(input.Key{Kind: input.CtrlQ})
			keys, empty, ok := c.ended(p, "", "", of.err)
			if !ok || empty != of.empty || !slices.Equal(kinds(keys), []input.Kind{input.Rune}) {
				t.Fatalf("%s: %+v, empty %v, ok %v", name, keys, empty, ok)
			}
		}
	})

	t.Run("Esc and Ctrl+C give the read up", func(t *testing.T) {
		for _, kind := range []input.Kind{input.Esc, input.CtrlC} {
			c := &clipboard{}
			of := c.begin("")
			c.waits(rune_)
			if c.waits(input.Key{Kind: kind}) {
				t.Fatal("it goes on")
			}
			if c.waits(rune_) {
				t.Fatal("nothing is read any more")
			}
			if keys, _, ok := c.ended(of, "", "tarde", nil); ok || keys != nil {
				t.Fatalf("it was given up: %+v", keys)
			}
		}
	})

	t.Run("an old read says nothing and the new one goes on", func(t *testing.T) {
		c := &clipboard{}
		old := c.begin("")
		now := c.begin("")
		c.waits(rune_)
		if _, empty, ok := c.ended(old, "", "", nil); ok || empty {
			t.Fatal("that one is old")
		}
		if keys, _, ok := c.ended(now, "", "a", nil); !ok || len(keys) != 2 {
			t.Fatalf("the new one: %+v", keys)
		}
	})

	t.Run("a question that came meanwhile gets none of it", func(t *testing.T) {
		c := &clipboard{}
		of := c.begin("uno")
		c.waits(enter)
		if keys, empty, ok := c.ended(of, "dos", "hola", nil); ok || empty || keys != nil {
			t.Fatalf("%+v", keys)
		}
		if c.waits(enter) {
			t.Fatal("it ended")
		}
	})
}
