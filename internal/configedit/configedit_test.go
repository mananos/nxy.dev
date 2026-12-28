package configedit

import (
	"strings"
	"testing"
)

func TestBranchProposeIsABool(t *testing.T) {
	if !IsField("branch.propose") {
		t.Fatal("branch.propose is not a field")
	}
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("branch.propose", v); !ok {
			t.Errorf("%v rejected: %s", v, why)
		}
	}
	if ok, _ := Validate("branch.propose", "yes"); ok {
		t.Error("yes accepted")
	}
}

func TestReviewEngineField(t *testing.T) {
	if !IsField("review.engine") {
		t.Fatal("review.engine is not a field")
	}
	for _, v := range []any{"agent", "claude-p", nil} {
		if ok, why := Validate("review.engine", v); !ok {
			t.Errorf("%v rejected: %s", v, why)
		}
	}
	for _, v := range []any{"pi", true, 1} {
		if ok, _ := Validate("review.engine", v); ok {
			t.Errorf("%v accepted", v)
		}
	}
	if len(Engines) != 2 || Engines[0] != "agent" || Engines[1] != "claude-p" {
		t.Fatalf("engines %v", Engines)
	}
	cases := []struct {
		name     string
		cfg      map[string]any
		want     string
		warnsHas string
	}{
		{"missing", map[string]any{}, "agent", ""},
		{"nil config", nil, "agent", ""},
		{"null", map[string]any{"review": map[string]any{"engine": nil}}, "agent", ""},
		{"agent", map[string]any{"review": map[string]any{"engine": "agent"}}, "agent", ""},
		{"claude-p", map[string]any{"review": map[string]any{"engine": "claude-p"}}, "claude-p", ""},
		{"invalid", map[string]any{"review": map[string]any{"engine": "pi"}}, "agent", "agent, claude-p"},
		{"not a string", map[string]any{"review": map[string]any{"engine": 3.0}}, "agent", "agent, claude-p"},
	}
	for _, c := range cases {
		got, warn := EngineOf(c.cfg)
		if got != c.want {
			t.Errorf("%s: engine %q, want %q", c.name, got, c.want)
		}
		if (warn != "") != (c.warnsHas != "") || !strings.Contains(warn, c.warnsHas) {
			t.Errorf("%s: warning %q", c.name, warn)
		}
	}
	bad := Invalid(map[string]any{"review": map[string]any{"engine": "pi"}})
	if len(bad) != 1 || bad[0].Key != "review.engine" || !strings.Contains(bad[0].Message(), "agent, claude-p") {
		t.Fatalf("invalid %+v", bad)
	}
	if len(Invalid(map[string]any{"review": map[string]any{"engine": "claude-p"}})) != 0 {
		t.Error("valid engine reported")
	}
}

func TestReviewEngineLayers(t *testing.T) {
	files := Files{
		User: map[string]any{"review": map[string]any{"engine": "claude-p"}},
		Repo: map[string]any{"review": map[string]any{"engine": "agent"}},
	}
	if got := SourcesOf("review.engine", files, nil); got != SourceRepo {
		t.Errorf("both layers: %s", got)
	}
	if got := SourcesOf("review.engine", Files{User: files.User}, nil); got != SourceUser {
		t.Errorf("user only: %s", got)
	}
	if got := SourcesOf("review.engine", Files{}, nil); got != SourceDefault {
		t.Errorf("none: %s", got)
	}
}

func TestShellLangField(t *testing.T) {
	if !IsField("shell.lang") {
		t.Fatal("shell.lang is not a field")
	}
	for _, v := range []any{"es", "en", nil} {
		if ok, why := Validate("shell.lang", v); !ok {
			t.Errorf("%v rejected: %s", v, why)
		}
	}
	for _, v := range []any{"fr", "es-AR", "default", true} {
		if ok, _ := Validate("shell.lang", v); ok {
			t.Errorf("%v accepted", v)
		}
	}
}

func TestBatchesPauseIsABool(t *testing.T) {
	if !IsField("batches.pause") {
		t.Fatal("batches.pause is not a field")
	}
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("batches.pause", v); !ok {
			t.Errorf("%v rejected: %s", v, why)
		}
	}
	for _, v := range []any{"yes", "true", 1} {
		if ok, _ := Validate("batches.pause", v); ok {
			t.Errorf("%v accepted", v)
		}
	}
}

func TestShellUpdates(t *testing.T) {
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("shell.updates", v); !ok {
			t.Errorf("shell.updates=%v: %s", v, why)
		}
	}
	if ok, _ := Validate("shell.updates", "no"); ok {
		t.Error("shell.updates takes a text")
	}
}

func TestShellAnimationField(t *testing.T) {
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("shell.animation", v); !ok {
			t.Errorf("shell.animation=%v: %s", v, why)
		}
	}
	if ok, _ := Validate("shell.animation", "no"); ok {
		t.Error("shell.animation takes a text")
	}
}

func TestShellSoundField(t *testing.T) {
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("shell.sound", v); !ok {
			t.Errorf("shell.sound=%v: %s", v, why)
		}
	}
	if ok, _ := Validate("shell.sound", "no"); ok {
		t.Error("shell.sound takes a text")
	}
}

func TestConfigShellWeb(t *testing.T) {
	for _, v := range []any{true, false, nil} {
		if ok, why := Validate("shell.web", v); !ok {
			t.Errorf("shell.web=%v: %s", v, why)
		}
	}
	if ok, _ := Validate("shell.web", "no"); ok {
		t.Error("shell.web takes a text")
	}
}
