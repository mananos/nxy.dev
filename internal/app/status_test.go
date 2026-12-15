package app

import (
	"context"
	"reflect"
	"testing"
)

func TestStatusQueue(t *testing.T) {
	dir := t.TempDir()
	h, st := flowHooks(false)
	id := seed(t, h, st, dir, runningState, runningNext)
	v, err := h.Status(context.Background(), dir)
	if err != nil || len(v.Queued) != 0 {
		t.Fatalf("no queue: %+v %v", v, err)
	}
	f := st.feats[id]
	f.QueuedChanges = []string{"primero", "segundo"}
	st.feats[id] = f
	v, err = h.Status(context.Background(), dir)
	if err != nil || !reflect.DeepEqual(v.Queued, []string{"primero", "segundo"}) {
		t.Fatalf("queue = %+v %v", v.Queued, err)
	}
}
