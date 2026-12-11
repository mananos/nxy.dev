package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/version"
)

// isolate keeps the real user config, settings and rtk out of a test.
func isolate(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("NXY_HOME", d)
	t.Setenv("HOME", d)
	t.Setenv("USERPROFILE", d)
	t.Setenv("NXY_RTK_PATH", "")
}

func TestHookEvents(t *testing.T) {
	isolate(t)
	cases := []struct{ name, tool string }{
		{"SessionStart", ""},
		{"PreToolUse", "Bash"},
		{"PreToolUse", "Edit"},
		{"PreToolUse", "Grep"},
		{"PreToolUse", "Agent"},
		{"PreToolUse", "AskUserQuestion"},
		{"PostToolUse", "Bash"},
		{"PostToolUse", "Agent"},
		{"UserPromptSubmit", ""},
		{"SubagentStop", ""},
		{"Stop", ""},
	}
	for _, c := range cases {
		payload := `{"hook_event_name":"` + c.name + `","tool_name":"` + c.tool + `","session_id":"s1","cwd":"/tmp"}`
		var out, errb bytes.Buffer
		if code := run([]string{"hook"}, strings.NewReader(payload), &out, &errb); code != 0 {
			t.Errorf("%s/%s: exit %d", c.name, c.tool, code)
		}
		if out.Len() != 0 {
			t.Errorf("%s/%s: stdout %q", c.name, c.tool, out.String())
		}
	}
}

func TestHookGarbage(t *testing.T) {
	isolate(t)
	var out, errb bytes.Buffer
	if code := run([]string{"hook"}, strings.NewReader("garbage"), &out, &errb); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout %q", out.String())
	}
	if errb.Len() == 0 {
		t.Fatal("expected a stderr line")
	}
}

func TestVersion(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.TrimSpace(out.String()) != version.Version {
		t.Fatalf("got %q", out.String())
	}
}

type failReader struct{ t *testing.T }

func (f failReader) Read([]byte) (int, error) {
	f.t.Error("stdin was read")
	return 0, io.EOF
}

func TestRunDoesNotReadStdin(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"version"}, failReader{t}, &out, &errb); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestTuiRemoved(t *testing.T) {
	if _, ok := commands["tui"]; ok {
		t.Fatal("tui is still registered")
	}
	if strings.Contains(usage, "tui") {
		t.Fatalf("usage names tui: %q", usage)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"tui"}, strings.NewReader(""), &out, &errb); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errb.String(), "no conozco el comando") {
		t.Fatalf("stderr: %q", errb.String())
	}
	if strings.Contains(usage, "tui") {
		t.Fatalf("usage names tui: %q", usage)
	}
}

func TestActionRemoved(t *testing.T) {
	if _, ok := commands["action"]; ok {
		t.Fatal("action is still registered")
	}
	if strings.Contains(usage, "action") {
		t.Fatalf("usage names action: %q", usage)
	}
	for _, sub := range []string{"decide", "pick", "reopen"} {
		var out, errb bytes.Buffer
		if code := run([]string{"action", sub}, strings.NewReader(""), &out, &errb); code != 1 {
			t.Fatalf("%s: exit %d", sub, code)
		}
		if !strings.Contains(errb.String(), "no conozco el comando") {
			t.Fatalf("%s: stderr: %q", sub, errb.String())
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"nope"}, strings.NewReader(""), &out, &errb); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if code := run(nil, strings.NewReader(""), &out, &errb); code != 1 {
		t.Fatalf("no args: exit %d", code)
	}
}
