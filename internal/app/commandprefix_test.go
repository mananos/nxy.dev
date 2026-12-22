package app

import (
	"context"
	"testing"
)

// A host that declares no command prefix has no commands: the bare words are ordinary prompts.
func TestCommandNeedsHostPrefix(t *testing.T) {
	for _, p := range []string{"feature add a flag", "engineer add a cache", "change add a flag", "hola\nfeature algo"} {
		h, st := flowHooks(false)
		h.Names = HostNames{}
		r := h.Handle(context.Background(), prompt(p))
		if r.Next != nil || r.Deny != "" || r.Notice != "" || len(st.feats) != 0 {
			t.Errorf("%q was taken as a command: %+v", p, r)
		}
	}
}
