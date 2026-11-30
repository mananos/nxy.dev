package app

import (
	"context"
	"testing"
)

func TestFeatureFromWorktreeFolderIsListed(t *testing.T) {
	h, _, _ := sessionHooks()
	h.Repos = coRepos{}
	ctx := context.Background()
	if a := h.Handle(ctx, promptFrom("s1", "/main", "/nxy:feature one")); a.Next == nil {
		t.Fatalf("A = %+v", a)
	}
	b := h.Handle(ctx, promptFrom("s2", "/main-wt", "/nxy:feature two"))
	if b.Next == nil {
		t.Fatalf("B = %+v", b)
	}
	list, err := h.Store.Features(ctx, FeatureFilter{Active: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range list {
		if f.ID == b.Next.Feature.ID {
			found = true
		}
	}
	if len(list) != 2 || !found {
		t.Errorf("active features = %d, B listed = %v", len(list), found)
	}
}
