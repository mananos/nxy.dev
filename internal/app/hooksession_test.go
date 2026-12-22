package app

import (
	"context"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/filter"
)

func TestSessionStartLeavesAnotherLiveSessionsBatches(t *testing.T) {
	h, st := flowHooks(false)
	ctx := context.Background()
	sess := newFakeSessions()
	h.Sessions = sess
	id := parallelFeature(t, h, st)
	h.Handle(ctx, laneEv("PreToolUse", id, "t2", 2))
	h.Handle(ctx, laneEv("PreToolUse", id, "t3", 3))
	_ = sess.LinkFeature(ctx, "A", id)
	r := h.Handle(ctx, HookEvent{Name: "SessionStart", Source: "startup", SessionID: "B", ProjectDir: "/p", Cwd: "/p"})
	got := st.feats[id]
	if len(got.Lanes) != 2 || len(got.State.Unlaunched()) != 0 {
		t.Fatalf("batches were relaunched: lanes %+v state %+v", got.Lanes, got.State)
	}
	if !strings.Contains(r.Notice, id) || !strings.Contains(r.Notice, "otra sesión") || r.Next != nil || r.Context != "" {
		t.Errorf("response = %+v", r)
	}
}

func TestSessionStartForwardedNotice(t *testing.T) {
	ev := HookEvent{Name: "SessionStart", Source: "startup"}
	h := Hooks{Names: testNames, ForwardedFrom: "2.2.2"}
	n := h.Handle(context.Background(), ev).Notice
	if !strings.Contains(n, "2.2.2") || !strings.Contains(n, "reiniciá Claude Code") {
		t.Errorf("notice = %q", n)
	}
	if n := (Hooks{Names: testNames}).Handle(context.Background(), ev).Notice; strings.Contains(n, "reiniciá") {
		t.Errorf("sin reenvío: %q", n)
	}
}

func TestSessionStartAutoModeRtk(t *testing.T) {
	start := func(s filter.Settings, info filter.EngineInfo, mode string) string {
		h := Hooks{Names: testNames, Config: fakeConfig{s}, Engine: fakeEngine{info: info}}
		return h.Handle(context.Background(), HookEvent{Name: "SessionStart", Source: "startup", PermissionMode: mode}).Context
	}
	rtk := filter.EngineInfo{Engine: "rtk", RtkPath: "rtk"}
	if c := start(on, rtk, "auto"); !strings.Contains(c, "rtk git status") {
		t.Errorf("auto: %q", c)
	}
	pinned := filter.EngineInfo{Engine: "rtk", RtkPath: "C:/tools/rtk.exe"}
	if c := start(on, pinned, "auto"); !strings.Contains(c, "PowerShell: `& \"C:/tools/rtk.exe\" git status`") {
		t.Errorf("pinned: %q", c)
	}
	for _, mode := range []string{"default", ""} {
		if c := start(on, rtk, mode); strings.Contains(c, "rtk") {
			t.Errorf("mode %q: %q", mode, c)
		}
	}
	off := on
	off.Enabled = false
	if c := start(off, rtk, "auto"); strings.Contains(c, "rtk") {
		t.Errorf("filter off: %q", c)
	}
	hooked := filter.EngineInfo{Engine: "rtk", RtkPath: "rtk", RtkHookDetected: true}
	if c := start(on, hooked, "auto"); strings.Contains(c, "rtk") {
		t.Errorf("rtk hook: %q", c)
	}
}
