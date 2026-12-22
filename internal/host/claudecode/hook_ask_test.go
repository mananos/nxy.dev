package claudecode

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/app"
)

func TestEncodeAskWritesTheAskUserQuestionInput(t *testing.T) {
	ask := &app.AskSpec{Question: "¿Con cuál seguimos?", Header: "Notas", Options: []app.AskOption{
		{Label: "N1 · uno", Description: "d"}, {Label: "Ninguna", Description: "x"},
	}}
	m := encode(t, app.HookEvent{Name: "UserPromptSubmit"}, app.HookResponse{Ask: ask})
	h := m["hookSpecificOutput"].(map[string]any)
	ctx := h["additionalContext"].(string)
	for _, want := range []string{"AskUserQuestion", `"question":"¿Con cuál seguimos?"`, `"header":"Notas"`, `"multiSelect":false`, `"label":"N1 · uno"`} {
		if !strings.Contains(ctx, want) {
			t.Errorf("context lacks %q: %s", want, ctx)
		}
	}
}

func TestDecodeQuestions(t *testing.T) {
	in := `{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","cwd":"/p","tool_input":{"questions":[
	  {"question":"¿Uno?","header":"H","multiSelect":true,"options":[{"label":"A","description":"da"},{"label":"B"}]}]}}`
	ev, err := Decode(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Questions) != 1 || ev.Questions[0] != "¿Uno?" {
		t.Errorf("questions = %+v", ev.Questions)
	}
}

func TestEncodeTitleIsATerminalSequenceEvenAlone(t *testing.T) {
	m := encode(t, app.HookEvent{Name: "PostToolUse", Tool: app.ToolAskUser}, app.HookResponse{Title: app.TitlePending})
	if m["terminalSequence"] != "\x1b]2;● nxy: decisión pendiente\x07" {
		t.Errorf("pending = %q", m["terminalSequence"])
	}
	m = encode(t, app.HookEvent{Name: "PostToolUse", Tool: app.ToolAskUser}, app.HookResponse{Title: app.TitleRestore})
	if m["terminalSequence"] != "\x1b]2;\x07" {
		t.Errorf("restore = %q", m["terminalSequence"])
	}
}

func TestEncodeTitleRidesWithTheContext(t *testing.T) {
	m := encode(t, app.HookEvent{Name: "PostToolUse", Tool: app.ToolAskUser}, app.HookResponse{Context: "x", Title: app.TitleRestore})
	if m["terminalSequence"] == nil || m["hookSpecificOutput"] == nil {
		t.Errorf("out = %v", m)
	}
}

func TestEncodeNoTitleNoOutput(t *testing.T) {
	var b strings.Builder
	if err := Encode(&b, app.HookEvent{Name: "PostToolUse"}, app.HookResponse{}); err != nil || b.Len() != 0 {
		t.Errorf("out = %q, err = %v", b.String(), err)
	}
}

func TestEncodeStopBlockIsADecisionBlock(t *testing.T) {
	m := encode(t, app.HookEvent{Name: app.EventTurnEnd}, app.HookResponse{Block: "save a note"})
	if m["decision"] != "block" || m["reason"] != "save a note" {
		t.Errorf("out = %v", m)
	}
}

func TestDecodeSessionEndReason(t *testing.T) {
	ev, err := Decode(strings.NewReader(`{"hook_event_name":"SessionEnd","session_id":"s1","reason":"clear","cwd":"/p"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Name != "SessionEnd" || ev.Reason != "clear" || ev.SessionID != "s1" {
		t.Errorf("event = %+v", ev)
	}
}

func TestDecodeMultiSelectListAnswers(t *testing.T) {
	in := `{"hook_event_name":"PostToolUse","tool_name":"AskUserQuestion","cwd":"/p","tool_response":{"answers":{"q1":["B1 a","B2 b"],"q2":"B3","q3":[1,2]}}}`
	ev, err := Decode(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Answers["q1"] != "B1 a, B2 b" || ev.Answers["q2"] != "B3" {
		t.Errorf("answers = %v", ev.Answers)
	}
	if _, ok := ev.Answers["q3"]; ok {
		t.Errorf("non-string list kept: %v", ev.Answers)
	}
}

func TestDecodeStopHookActive(t *testing.T) {
	ev, err := Decode(strings.NewReader(`{"hook_event_name":"Stop","cwd":"/p","stop_hook_active":true}`))
	if err != nil || !ev.StopHookActive {
		t.Errorf("ev = %+v, err = %v", ev, err)
	}
}

func TestEncodePreToolDenyCarriesTheAskUserInput(t *testing.T) {
	ask := &app.AskSpec{Question: "¿Arreglo chico?", Header: "Código", Options: []app.AskOption{{Label: "Arreglo chico", Description: "d"}, {Label: "Abrir una feature", Description: "e"}}}
	m := encode(t, app.HookEvent{Name: "PreToolUse", Tool: "Edit"}, app.HookResponse{Deny: "nxy: no feature is active", Ask: ask})
	out, _ := m["hookSpecificOutput"].(map[string]any)
	reason, _ := out["permissionDecisionReason"].(string)
	if out["permissionDecision"] != "deny" || !strings.HasPrefix(reason, "nxy: no feature is active") ||
		!strings.Contains(reason, "AskUserQuestion") || !strings.Contains(reason, `"question":"¿Arreglo chico?"`) || !strings.Contains(reason, "Abrir una feature") {
		t.Errorf("out = %v", m)
	}
}

func TestEncodeStopAskIsADecisionBlock(t *testing.T) {
	ask := &app.AskSpec{Question: "¿Qué reglas?", Header: "Reglas", MultiSelect: true, Options: []app.AskOption{{Label: "B1 x", Description: "d"}, {Label: "B2 y", Description: "d"}}}
	m := encode(t, app.HookEvent{Name: app.EventTurnEnd}, app.HookResponse{Ask: ask})
	reason, _ := m["reason"].(string)
	if m["decision"] != "block" || !strings.Contains(reason, "AskUserQuestion") || !strings.Contains(reason, "¿Qué reglas?") {
		t.Errorf("out = %v", m)
	}
}
