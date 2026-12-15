package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/design"
	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/store/sqlite"
)

// flowRepo makes a temp repo, enters it and returns its directory as the process sees it.
func flowRepo(t *testing.T) string {
	t.Helper()
	isolate(t)
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "config"), []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}

func runCmd(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func hookCall(t *testing.T, payload map[string]any) string {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := payload["prompt"].(string); strings.HasPrefix(p, "/nxy:feature") || strings.HasPrefix(p, "/nxy:engineer") {
		skipBootstrapOffer(t, fmt.Sprint(payload["cwd"]))
	}
	code, out, errb := runCmd(t, string(b), "hook")
	if code != 0 {
		t.Fatalf("hook exit %d: %s", code, errb)
	}
	if p, _ := payload["prompt"].(string); strings.HasPrefix(p, "/nxy:feature") {
		// the feature starts at the routing step: these tests follow the large path
		// (best effort: a second feature, or a refused start, has nothing to route here)
		if _, sout, _ := runCmd(t, "", "status"); strings.Contains(sout, "feature: ") && strings.Contains(out, "choose the road") {
			if rc, rout, _ := runCmd(t, "", "feature", "route", "large", "--why", "test", "--feature", featureID(t)); rc == 0 {
				return rout
			}
		}
	}
	return out
}

// skipBootstrapOffer marks the first-rules bootstrap of the repo as already offered, so a feature
// starts at once (the offer has its own tests).
func skipBootstrapOffer(t *testing.T, dir string) {
	t.Helper()
	_, st, err := openMemory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.MarkOffered(context.Background(), repoKeys{}.Key(dir)); err != nil {
		t.Fatal(err)
	}
}

func featureID(t *testing.T) string {
	t.Helper()
	_, out, _ := runCmd(t, "", "status")
	for _, l := range strings.Split(out, "\n") {
		if id, ok := strings.CutPrefix(l, "feature: "); ok {
			return strings.TrimSpace(id)
		}
	}
	t.Fatalf("no feature in status: %q", out)
	return ""
}

const flowPlan = `{"title":"Flag","criteria":[{"id":"R1","text":"adds the flag","test":"tdd"}],` +
	`"batches":[{"n":1,"title":"flag","covers":["R1"],"change":[{"at":"cmd/main.go:10","what":"parse the flag"}],` +
	`"test":{"kind":"new","name":"TestFlag","accept":"go test ./cmd/"},"risk":"low"}]}`

func TestFeatureFlowEndToEnd(t *testing.T) {
	repo := flowRepo(t)
	request := "add a flag\nwith  two lines"

	out := hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:feature " + request})
	if !strings.Contains(out, "nxy:planner") {
		t.Fatalf("no planner dispatch: %s", out)
	}
	id := featureID(t)

	out = hookCall(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Agent", "cwd": repo,
		"tool_input": map[string]any{"subagent_type": "nxy:planner", "prompt": "feature " + id}})
	var upd map[string]any
	if err := json.Unmarshal([]byte(out), &upd); err != nil {
		t.Fatalf("bad json %q: %v", out, err)
	}
	b, _ := json.Marshal(upd)
	if !strings.Contains(string(b), "updatedInput") || !strings.Contains(string(b), "with  two lines") {
		t.Fatalf("prompt not injected with the literal request: %s", out)
	}

	if code, _, errb := runCmd(t, `{"title":"x","bogus":1}`, "plan", "save", "--feature", id); code != 1 || !strings.Contains(errb, "bogus") {
		t.Fatalf("unknown field: code %d, stderr %q", code, errb)
	}
	if code, _, errb := runCmd(t, `{"title":"","criteria":[],"batches":[]}`, "plan", "save", "--feature", id); code != 1 || errb == "" {
		t.Fatalf("invalid plan: code %d, stderr %q", code, errb)
	}
	code, stdout, errb := runCmd(t, flowPlan, "plan", "save", "--feature", id)
	if code != 0 || !strings.Contains(stdout, "plan r1 saved") {
		t.Fatalf("valid plan: code %d, out %q, err %q", code, stdout, errb)
	}

	out = hookCall(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Agent", "cwd": repo,
		"tool_input": map[string]any{"subagent_type": "nxy:planner", "prompt": "x"}})
	if !strings.Contains(out, "additionalContext") || !strings.Contains(out, "verbatim") {
		t.Fatalf("no checkpoint to show: %s", out)
	}

	question := "¿Aprobás el plan " + id + " r1 de nxy?"
	hookCall(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion", "cwd": repo,
		"tool_response": map[string]any{"answers": map[string]any{question: "Aprobar"}}})
	if _, out, _ := runCmd(t, "", "status"); !strings.Contains(out, "Lote 1") {
		t.Fatalf("status after approve: %q", out)
	}

	edit := map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Edit", "cwd": repo,
		"tool_input": map[string]any{"file_path": filepath.Join(repo, "a.go")}}
	if out := hookCall(t, edit); !strings.Contains(out, `"deny"`) {
		t.Fatalf("edit not denied: %q", out)
	}

	planFile := filepath.Join(os.Getenv("NXY_HOME"), "plans", id+".md")
	if err := os.MkdirAll(filepath.Dir(planFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planFile, []byte("# plan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runCmd(t, "", "feature", "stop"); code != 0 || !strings.Contains(out, "paré la feature") {
		t.Fatalf("stop: code %d, out %q", code, out)
	}
	if _, err := os.Stat(planFile); !os.IsNotExist(err) {
		t.Fatalf("plan file not deleted: %v", err)
	}
	if _, out, _ := runCmd(t, "", "status"); !strings.Contains(out, "no hay una feature activa") {
		t.Fatalf("status after stop: %q", out)
	}
	// Without a feature the frame is gone: text passes, code is the write gate's (by file type).
	text := map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Edit", "cwd": repo,
		"tool_input": map[string]any{"file_path": filepath.Join(repo, "notes.md")}}
	if out := hookCall(t, text); out != "" {
		t.Fatalf("text edit denied after stop: %q", out)
	}
	if out := hookCall(t, edit); !strings.Contains(out, "no feature is active") {
		t.Fatalf("code edit after stop not stopped by the write gate: %q", out)
	}
	if code, _, _ := runCmd(t, "", "feature", "stop"); code != 1 {
		t.Fatalf("second stop exit %d", code)
	}
}

func TestBackgroundPlannerEndToEnd(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:feature add a flag"})
	id := featureID(t)

	hookCall(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Agent", "cwd": repo,
		"tool_input": map[string]any{"subagent_type": "nxy:planner", "prompt": "feature " + id}})
	out := hookCall(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Agent", "cwd": repo,
		"tool_input":    map[string]any{"subagent_type": "nxy:planner", "prompt": "x"},
		"tool_response": map[string]any{"isAsync": true, "status": "async_launched", "agentId": "a1"}})
	if !strings.Contains(out, "background") {
		t.Fatalf("launch does not say wait: %q", out)
	}
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "estado: Trabajando\npaso: Planificando\n") {
		t.Fatalf("status after launch: %q", st)
	}

	if code, so, errb := runCmd(t, flowPlan, "plan", "save", "--feature", id); code != 0 || !strings.Contains(so, "plan r1 saved") {
		t.Fatalf("plan save: code %d, out %q, err %q", code, so, errb)
	}
	if out := hookCall(t, map[string]any{"hook_event_name": "SubagentStop", "cwd": repo,
		"agent_id": "a1", "agent_type": "nxy:planner"}); out != "" {
		t.Fatalf("SubagentStop should print nothing: %q", out)
	}
	out = hookCall(t, map[string]any{"hook_event_name": "Stop", "cwd": repo})
	if !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "do not repeat it") || !strings.Contains(out, "AskUserQuestion") {
		t.Fatalf("Stop did not deliver the checkpoint: %q", out)
	}
	if out := hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "sigo"}); out != "" {
		t.Fatalf("checkpoint delivered twice: %q", out)
	}
}

func TestPlanSaveOnStoppedFeature(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:feature add a flag"})
	id := featureID(t)
	if code, _, _ := runCmd(t, "", "feature", "stop"); code != 0 {
		t.Fatalf("stop exit %d", code)
	}
	code, _, errb := runCmd(t, flowPlan, "plan", "save", "--feature", id)
	if code != 1 || !strings.Contains(errb, "not planning") {
		t.Fatalf("save on stopped: code %d, stderr %q", code, errb)
	}
	path, err := platform.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := sqlite.Open(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	f, err := s.Feature(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if f.Plan != nil || f.PlanRev != 0 || f.State.Phase != domain.PhaseDone {
		t.Fatalf("stopped feature changed: plan %v, rev %d, phase %s", f.Plan, f.PlanRev, f.State.Phase)
	}
	if out := hookCall(t, map[string]any{"hook_event_name": "SubagentStop", "cwd": repo,
		"agent_id": "a1", "agent_type": "nxy:planner"}); out != "" {
		t.Fatalf("SubagentStop of a stopped feature printed %q", out)
	}
}

const flowExtension = `{"title":"Flag","criteria":[{"id":"R1","text":"adds the flag","test":"tdd"}],` +
	`"batches":[{"n":1,"title":"changed by the planner","covers":["R1"],"change":[{"at":"cmd/main.go:10","what":"x"}],` +
	`"test":{"kind":"new","name":"TestFlag","accept":"go test ./cmd/"},"risk":"low"},` +
	`{"n":2,"title":"second","covers":["R1"],"change":[{"at":"cmd/main.go:20","what":"second flag"}],` +
	`"test":{"kind":"new","name":"TestSecond","accept":"go test ./cmd/"},"risk":"low"}]}`

func TestExtensionPlanEndToEnd(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:feature add a flag"})
	id := featureID(t)
	if code, so, errb := runCmd(t, flowPlan, "plan", "save", "--feature", id); code != 0 {
		t.Fatalf("plan save: code %d, out %q, err %q", code, so, errb)
	}
	hookCall(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion", "cwd": repo,
		"tool_response": map[string]any{"answers": map[string]any{"¿Aprobás el plan " + id + " r1 de nxy?": "Aprobar"}}})

	// the batch is done and the feature reviews
	path, err := platform.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := sqlite.Open(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Transition(ctx, id, func(f domain.Feature) (domain.Feature, error) {
		f.State.Phase = domain.PhaseReviewing
		f.State.Steps = []domain.Step{{N: 1, Status: domain.StepAccepted}}
		return f, nil
	}); err != nil {
		t.Fatal(err)
	}

	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:change add a second flag"})
	if _, out, _ := runCmd(t, "", "status"); !strings.Contains(out, "Planificando") {
		t.Fatalf("status after /nxy:change: %q", out)
	}
	if code, so, errb := runCmd(t, flowExtension, "plan", "save", "--feature", id); code != 0 || !strings.Contains(so, "plan r2 saved") {
		t.Fatalf("extension save: code %d, out %q, err %q", code, so, errb)
	}
	hookCall(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion", "cwd": repo,
		"tool_response": map[string]any{"answers": map[string]any{"¿Aprobás el plan " + id + " r2 de nxy?": "Aprobar"}}})
	f, err := s.Feature(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if f.State.Phase != domain.PhaseRunningBatch || f.Next.Batch != 2 || f.Plan.Batches[0].Title != "flag" {
		t.Fatalf("after approve: state %+v next %+v batch 1 %q", f.State, f.Next, f.Plan.Batches[0].Title)
	}
}

func batchPlan(accept string) string {
	return `{"title":"Flag","criteria":[{"id":"R1","text":"adds the flag","test":"tdd"}],` +
		`"batches":[{"n":1,"title":"flag","covers":["R1"],"change":[{"at":"cmd/main.go:10","what":"parse the flag"}],` +
		`"test":{"kind":"new","name":"TestFlag","accept":` + strconvQuote(accept) + `},"risk":"low"}]}`
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// needSh looks only for sh (not bash) on purpose: these tests need a real POSIX sh for their Accept (`test -f`).
func needSh(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
}

func agentPre(t *testing.T, repo, role, prompt string) string {
	t.Helper()
	return hookCall(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Agent", "cwd": repo,
		"tool_input": map[string]any{"subagent_type": role, "prompt": prompt}})
}

func agentPost(t *testing.T, repo, role string, resp map[string]any) string {
	t.Helper()
	p := map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Agent", "cwd": repo,
		"tool_input": map[string]any{"subagent_type": role, "prompt": "x"}}
	if resp != nil {
		p["tool_response"] = resp
	}
	return hookCall(t, p)
}

func answer(t *testing.T, repo, question, label string) string {
	t.Helper()
	return hookCall(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion", "cwd": repo,
		"tool_response": map[string]any{"answers": map[string]any{question: label}}})
}

func subagentWrite(t *testing.T, repo, name string) string {
	t.Helper()
	return hookCall(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Write", "cwd": repo,
		"agent_id": "a1", "agent_type": "nxy:implementer",
		"tool_input": map[string]any{"file_path": filepath.Join(repo, name)}})
}

// approvedBatchFeature takes a feature through planning and approval; returns its id.
func approvedBatchFeature(t *testing.T, repo, accept string) string {
	t.Helper()
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:feature add a flag"})
	id := featureID(t)
	agentPre(t, repo, "nxy:planner", "feature "+id)
	if code, out, errb := runCmd(t, batchPlan(accept), "plan", "save", "--feature", id); code != 0 {
		t.Fatalf("plan save: code %d, out %q, err %q", code, out, errb)
	}
	agentPost(t, repo, "nxy:planner", nil)
	answer(t, repo, "¿Aprobás el plan "+id+" r1 de nxy?", "Aprobar")
	return id
}

func TestBatchFlowEndToEnd(t *testing.T) {
	needSh(t)
	repo := flowRepo(t)
	id := approvedBatchFeature(t, repo, "test -f done.txt")

	out := agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1")
	if !strings.Contains(out, "updatedInput") || !strings.Contains(out, "test -f done.txt") || !strings.Contains(out, "add a flag") {
		t.Fatalf("implementer prompt not injected: %s", out)
	}
	if code, out, errb := runCmd(t, "", "batch", "green", "--feature", id); code != 1 {
		t.Fatalf("green before red: code %d, out %q, err %q", code, out, errb)
	}
	if code, out, errb := runCmd(t, "", "batch", "red", "--feature", id); code != 0 || !strings.Contains(out, "red recorded") {
		t.Fatalf("red: code %d, out %q, err %q", code, out, errb)
	}
	if out := subagentWrite(t, repo, "done.txt"); strings.Contains(out, "deny") {
		t.Fatalf("subagent write denied: %s", out)
	}
	if err := os.WriteFile(filepath.Join(repo, "done.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errb := runCmd(t, "", "batch", "green", "--feature", id); code != 0 || !strings.Contains(out, "green recorded") {
		t.Fatalf("green: code %d, out %q, err %q", code, out, errb)
	}
	out = agentPost(t, repo, "nxy:implementer", nil)
	if !strings.Contains(out, "all batches are green") {
		t.Fatalf("no next step after the last green batch: %s", out)
	}
}

func TestBatchRedRefusedWhenAcceptPasses(t *testing.T) {
	needSh(t)
	repo := flowRepo(t)
	id := approvedBatchFeature(t, repo, "exit 0")
	agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1")
	if code, out, errb := runCmd(t, "", "batch", "red", "--feature", id); code != 1 || strings.Contains(out, "red recorded") {
		t.Fatalf("red with a passing Accept: code %d, out %q, err %q", code, out, errb)
	}
}

func TestBatchRetryAndDecision(t *testing.T) {
	needSh(t)
	repo := flowRepo(t)
	id := approvedBatchFeature(t, repo, "test -f done.txt")

	agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1")
	if code, _, _ := runCmd(t, "", "batch", "red", "--feature", id); code != 0 {
		t.Fatalf("red exit %d", code)
	}
	if err := os.WriteFile(filepath.Join(repo, "done.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCmd(t, "", "batch", "green", "--feature", id); code != 0 {
		t.Fatalf("green exit %d", code)
	}
	subagentWrite(t, repo, "late.txt") // a write after the green voids it
	if out := agentPost(t, repo, "nxy:implementer", nil); !strings.Contains(out, "failed verification") {
		t.Fatalf("no retry after a voided green: %s", out)
	}

	out := agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1")
	if !strings.Contains(out, "Previous attempt failed") {
		t.Fatalf("retry prompt without the failure: %s", out)
	}
	// the second attempt returns without proving anything
	out = agentPost(t, repo, "nxy:implementer", nil)
	if !strings.Contains(out, "Lote 1 fallido") {
		t.Fatalf("no batch_failed question: %s", out)
	}
	answer(t, repo, "nxy feature "+id+": el lote 1 falló dos veces — ¿qué hacemos?", "Parar")
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "no hay una feature activa") {
		t.Fatalf("status after Parar: %q", st)
	}
}

func TestBackgroundImplementerEndToEnd(t *testing.T) {
	needSh(t)
	repo := flowRepo(t)
	id := approvedBatchFeature(t, repo, "test -f done.txt")

	agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1")
	out := agentPost(t, repo, "nxy:implementer", map[string]any{"isAsync": true, "status": "async_launched", "agentId": "a1"})
	if !strings.Contains(out, "background") {
		t.Fatalf("launch does not say wait: %q", out)
	}
	if out := agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1"); !strings.Contains(out, "deny") {
		t.Fatalf("second dispatch while in the background not denied: %q", out)
	}
	if code, _, _ := runCmd(t, "", "batch", "red", "--feature", id); code != 0 {
		t.Fatalf("red exit %d", code)
	}
	if err := os.WriteFile(filepath.Join(repo, "done.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCmd(t, "", "batch", "green", "--feature", id); code != 0 {
		t.Fatalf("green exit %d", code)
	}
	tr := filepath.Join(t.TempDir(), "agent.jsonl")
	line := `{"type":"assistant","uuid":"u2","requestId":"req_1","timestamp":"2026-01-01T10:00:30.000Z","message":{"id":"msg_1","model":"claude-sonnet-4-6","role":"assistant","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(tr, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := hookCall(t, map[string]any{"hook_event_name": "SubagentStop", "cwd": repo,
		"agent_id": "a1", "agent_type": "nxy:implementer", "agent_transcript_path": tr}); out != "" {
		t.Fatalf("SubagentStop should print nothing: %q", out)
	}
	dbPath, err := platform.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	rs, err := sqlite.Open(context.Background(), dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := rs.AgentRuns(context.Background(), id)
	rs.Close()
	if err != nil || len(runs) != 1 || runs[0].AgentID != "a1" || runs[0].Batch != 1 || runs[0].Role != "implementer" {
		t.Fatalf("agent_runs = %+v, err %v", runs, err)
	}
	out = hookCall(t, map[string]any{"hook_event_name": "Stop", "cwd": repo})
	if !strings.Contains(out, `"decision":"block"`) || !strings.Contains(out, "all batches are green") {
		t.Fatalf("Stop did not deliver the result: %q", out)
	}
	if out := hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "sigo"}); out != "" {
		t.Fatalf("result delivered twice: %q", out)
	}
}

func TestBashHookDoesNotOpenDB(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash", "cwd": repo,
		"tool_input": map[string]any{"command": "git status"}})
	if _, err := os.Stat(filepath.Join(os.Getenv("NXY_HOME"), "nxy.db")); !os.IsNotExist(err) {
		t.Fatalf("db opened by a Bash hook: %v", err)
	}
}

func TestDesignForkSavesOptions(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:engineer add a flag"})
	id := featureID(t)
	if code, _, errb := runCmd(t, `{"forks":["where the flag lives"]}`, "design", "agenda", "--feature", id); code != 0 {
		t.Fatalf("agenda: code %d, err %q", code, errb)
	}
	ok := `{"fork":"B1","options":[{"label":"cmd","pros":["simple"],"cons":["global"],"touches":"cmd/main.go","d2":"a -> b"},{"label":"config"}],"opinion":"A, unless config exists"}`
	if code, so, errb := runCmd(t, ok, "design", "fork", "--feature", id); code != 0 || !strings.Contains(so, "B1") {
		t.Fatalf("fork: code %d, out %q, err %q", code, so, errb)
	}
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "Diseñando") {
		t.Fatalf("status: %q", st)
	}
	dbPath, err := platform.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	rs, err := sqlite.Open(context.Background(), dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := rs.Feature(context.Background(), id)
	rs.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Design.Agenda) != 1 || len(f.Design.Agenda[0].Options) != 2 ||
		f.Design.Agenda[0].Opinion != "A, unless config exists" || f.Design.Current != "B1" {
		t.Fatalf("saved design = %+v", f.Design)
	}
	for name, in := range map[string]string{
		"not in agenda": `{"fork":"B9","options":[{"label":"a"},{"label":"b"}],"opinion":"x"}`,
		"one option":    `{"fork":"B1","options":[{"label":"a"}],"opinion":"x"}`,
	} {
		if code, _, errb := runCmd(t, in, "design", "fork", "--feature", id); code != 1 || errb == "" {
			t.Errorf("%s accepted: code %d, err %q", name, code, errb)
		}
	}
}

func TestDesignTodayCommand(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:engineer add a flag"})
	id := featureID(t)
	if code, _, errb := runCmd(t, `{"forks":["where the flag lives"]}`, "design", "agenda", "--feature", id); code != 0 {
		t.Fatalf("agenda: code %d, err %q", code, errb)
	}
	if code, so, errb := runCmd(t, `{"d2":"a -> b"}`, "design", "today", "--feature", id); code != 0 || !strings.Contains(so, "B1") {
		t.Fatalf("today: code %d, out %q, err %q", code, so, errb)
	}
	dbPath, err := platform.DBPath()
	if err != nil {
		t.Fatal(err)
	}
	rs, err := sqlite.Open(context.Background(), dbPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := rs.Feature(context.Background(), id)
	rs.Close()
	if err != nil {
		t.Fatal(err)
	}
	if f.Design.Today != "a -> b" {
		t.Fatalf("saved design = %+v", f.Design)
	}
	if code, _, errb := runCmd(t, "{\"d2\":\"```d2\\na\\n```\"}", "design", "today", "--feature", id); code != 1 || errb == "" {
		t.Errorf("fenced accepted: code %d, err %q", code, errb)
	}
}

func TestStdinBOM(t *testing.T) {
	repo := flowRepo(t)
	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:engineer add a flag"})
	id := featureID(t)
	const bom = "\xef\xbb\xbf"
	if code, _, errb := runCmd(t, bom+`{"forks":["where the flag lives"]}`, "design", "agenda", "--feature", id); code != 0 {
		t.Fatalf("agenda with BOM: code %d, err %q", code, errb)
	}
	if code, so, errb := runCmd(t, bom+`{"d2":"a -> b"}`, "design", "today", "--feature", id); code != 0 || !strings.Contains(so, "B1") {
		t.Fatalf("today with BOM: code %d, out %q, err %q", code, so, errb)
	}
}

// engineerToPlanning drives /nxy:engineer up to the planner dispatch, with one decided fork.
func engineerToPlanning(t *testing.T, repo string) string {
	t.Helper()
	out := hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:engineer add a flag\nwith  two lines"})
	if !strings.Contains(out, "nxy:") {
		t.Fatalf("no nxy instruction: %s", out)
	}
	id := featureID(t)
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "Diseñando") {
		t.Fatalf("not designing: %q", st)
	}
	if code, so, errb := runCmd(t, `{"forks":["where the flag lives"]}`, "design", "agenda", "--feature", id); code != 0 || !strings.Contains(so, "B1") {
		t.Fatalf("agenda: code %d, out %q, err %q", code, so, errb)
	}
	if code, _, errb := runCmd(t, `{"fork":"B9","text":"x","why":"y","scope":"task"}`, "design", "propose", "--feature", id); code != 1 || errb == "" {
		t.Fatalf("bad proposal accepted: code %d, err %q", code, errb)
	}
	code, so, errb := runCmd(t, `{"fork":"B1","text":"flag in cmd/main.go","why":"one place","dissent":"a config key would be better","scope":"task"}`, "design", "propose", "--feature", id)
	if code != 0 || !strings.Contains(so, "AskUserQuestion") {
		t.Fatalf("propose: code %d, out %q, err %q", code, so, errb)
	}
	answer(t, repo, design.ProposeQuestion(id, 1), design.LabelSave)

	code, so, errb = runCmd(t, `{"criteria":[{"id":"R1","text":"adds the flag"}],"d2":"a -> b"}`, "design", "close", "--feature", id)
	if code != 0 || !strings.Contains(so, "a -> b") {
		t.Fatalf("close: code %d, out %q, err %q", code, so, errb)
	}
	out = answer(t, repo, design.CloseQuestion(id), design.LabelClose)
	if !strings.Contains(out, "nxy:planner") {
		t.Fatalf("no planner after close: %s", out)
	}
	out = agentPre(t, repo, "nxy:planner", "feature "+id)
	if !strings.Contains(out, "updatedInput") || !strings.Contains(out, "flag in cmd/main.go") || !strings.Contains(out, "a -> b") {
		t.Fatalf("engineer prompt misses the design: %s", out)
	}
	return id
}

func TestEngineerFlowEndToEnd(t *testing.T) {
	repo := flowRepo(t)
	id := engineerToPlanning(t, repo)

	code, so, errb := runCmd(t, flowPlan, "plan", "save", "--feature", id)
	if code != 0 || !strings.Contains(so, "plan r1 saved") {
		t.Fatalf("plan save: code %d, out %q, err %q", code, so, errb)
	}
	out := agentPost(t, repo, "nxy:planner", nil)
	if !strings.Contains(out, "¿Aprobás el plan "+id) {
		t.Fatalf("no checkpoint to approve: %s", out)
	}
	answer(t, repo, "¿Aprobás el plan "+id+" r1 de nxy?", "Aprobar")
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "Lote 1") {
		t.Fatalf("status after approve: %q", st)
	}
}

func TestEngineerPlanGapsBackToDesign(t *testing.T) {
	repo := flowRepo(t)
	id := engineerToPlanning(t, repo)

	if code, _, errb := runCmd(t, `{"gaps":[]}`, "plan", "gaps", "--feature", id); code != 1 || errb == "" {
		t.Fatalf("empty gaps accepted: code %d, err %q", code, errb)
	}
	if code, _, errb := runCmd(t, `{"gaps":["what happens with an unknown flag"]}`, "plan", "gaps", "--feature", id); code != 0 {
		t.Fatalf("gaps: code %d, err %q", code, errb)
	}
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "Diseñando") {
		t.Fatalf("not back in the design: %q", st)
	}
}

func TestQueuedChangeEndToEnd(t *testing.T) {
	needSh(t)
	repo := flowRepo(t)
	const batch = `{"n":%d,"title":%q,"covers":["R1"],"change":[{"at":"cmd/main.go:10","what":"x"}],` +
		`"test":{"kind":"new","name":"TestX","accept":"test -f done.txt"},"risk":"low"}`
	head := `{"title":"Flag","criteria":[{"id":"R1","text":"adds the flag","test":"tdd"}],"batches":[`
	first := head + fmt.Sprintf(batch, 1, "one") + "," + fmt.Sprintf(batch, 2, "two") + "]}"

	hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:feature add a flag"})
	id := featureID(t)
	agentPre(t, repo, "nxy:planner", "feature "+id)
	if code, out, errb := runCmd(t, first, "plan", "save", "--feature", id); code != 0 {
		t.Fatalf("plan save: code %d, out %q, err %q", code, out, errb)
	}
	agentPost(t, repo, "nxy:planner", nil)
	answer(t, repo, "¿Aprobás el plan "+id+" r1 de nxy?", "Aprobar")

	agentPre(t, repo, "nxy:implementer", "feature "+id+" batch 1")
	if code, _, _ := runCmd(t, "", "batch", "red", "--feature", id); code != 0 {
		t.Fatalf("red exit %d", code)
	}
	// the change arrives while the batch runs: queued, not applied
	out := hookCall(t, map[string]any{"hook_event_name": "UserPromptSubmit", "cwd": repo, "prompt": "/nxy:change ahora con otro flag"})
	if !strings.Contains(out, "ahora con otro flag") {
		t.Fatalf("no queue notice: %q", out)
	}
	if _, st, _ := runCmd(t, "", "status"); strings.Contains(st, "Planificando") {
		t.Fatalf("a queued change replanned at once: %q", st)
	}
	if err := os.WriteFile(filepath.Join(repo, "done.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, o, errb := runCmd(t, "", "batch", "green", "--feature", id); code != 0 {
		t.Fatalf("green: code %d, out %q, err %q", code, o, errb)
	}
	agentPost(t, repo, "nxy:implementer", nil)
	if _, st, _ := runCmd(t, "", "status"); !strings.Contains(st, "Planificando") {
		t.Fatalf("the green did not replan: %q", st)
	}

	// batch 2 is replaced, batch 3 is new
	second := head + fmt.Sprintf(batch, 1, "one") + "," + fmt.Sprintf(batch, 3, "three") +
		`],"replaced":[{"n":2,"why":"lo cubre el lote 3"}]}`
	if code, so, errb := runCmd(t, second, "plan", "save", "--feature", id); code != 0 || !strings.Contains(so, "plan r2 saved") {
		t.Fatalf("replan save: code %d, out %q, err %q", code, so, errb)
	}
}
