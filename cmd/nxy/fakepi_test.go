package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// shellTestVar turns the test binary into nxy, or, run as node with the cli.js
// of a Pi, into a fake Pi. fakePiLockVar names a file that the fake keeps locked
// while it lives.
const (
	shellTestVar  = "NXY_SHELL_TEST"
	fakePiLockVar = "NXY_SHELL_TEST_LOCK"
	// fakeMissingVar set makes the fake say that rg and fd are not there.
	fakeMissingVar = "NXY_SHELL_TEST_MISSING"
	// fakeBridgeVar set makes the fake use a model of the bridge.
	fakeBridgeVar = "NXY_SHELL_TEST_BRIDGE"
)

func shellTestWanted() bool { return os.Getenv(shellTestVar) != "" }

// shellTestMain is the program the shell tests run.
func shellTestMain() {
	if len(os.Args) > 1 && strings.HasSuffix(os.Args[1], "cli.js") {
		fakeShellPi()
		return
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// installFakePi leaves a Pi that Locate finds: a node in the PATH, which is this
// binary, and a cli.js with its package.json. It returns the lock of the fake.
func installFakePi(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	cli := filepath.Join(root, "dist", "bundle", "cli.js")
	mustWrite(t, cli, "")
	mustWrite(t, filepath.Join(root, "package.json"), `{"version":"99.0.0"}`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(root, "bin", "node")
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(node), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(self, node); err != nil {
		copyExecutable(t, self, node)
	}
	lock := filepath.Join(root, "pi.lock")
	t.Setenv("PATH", filepath.Dir(node)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("NXY_PI", cli)
	t.Setenv(fakePiLockVar, lock)
	return lock
}

func copyExecutable(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

// installedPiSession is the session file the fake Pi says it goes on by.
func installedPiSession() string { return os.Getenv("NXY_PI") + ".jsonl" }

// fakeShellPi speaks the RPC of Pi. "largo" starts a turn that goes on until it
// is stopped, "colgado" stops reading, "pregunta" asks to choose a color,
// "limite" is rejected by a usage limit, and any other message is echoed.
func fakeShellPi() {
	// two live at once while the shell changes of conversation
	lock, err := platform.TryLock(os.Getenv(fakePiLockVar))
	if err != nil {
		lock, err = platform.TryLock(os.Getenv(fakePiLockVar) + "2")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer lock.Unlock()
	say := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	respond := func(id string, data any) {
		say(map[string]any{"type": "response", "id": id, "success": true, "data": data})
	}
	queue := func(steering []string) {
		say(map[string]any{"type": "queue_update", "steering": steering, "followUp": []string{}})
	}
	user := func(text string) {
		say(map[string]any{"type": "message_start", "message": map[string]any{"role": "user", "content": text}})
	}
	answer := func(text string) {
		say(map[string]any{"type": "message_start", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "pending"}})
		say(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "contentIndex": 0, "delta": text}})
	}
	models := []map[string]any{
		{"provider": "falso", "id": "uno", "name": "Uno", "contextWindow": 1000},
		{"provider": "otro", "id": "dos", "name": "Dos", "contextWindow": 1000},
	}
	if os.Getenv(fakeBridgeVar) != "" {
		models[0]["provider"] = "claude-bridge"
	}
	model := models[0]
	level := "off"
	queued := []string{}
	running := false
	asked := 0
	if os.Getenv(fakeMissingVar) != "" { // as the extension says it
		say(map[string]any{"type": "extension_ui_request", "id": "p1", "method": "setStatus",
			"statusKey": "nxy:faltan", "statusText": `["rg","fd"]`})
	}
	in := json.NewDecoder(os.Stdin)
	for {
		var c struct{ ID, Type, Message, Value, ModelID, Level string }
		if in.Decode(&c) != nil {
			return
		}
		switch c.Type {
		case "extension_ui_response":
			if c.ID == "color" {
				answer("elegido:" + c.Value)
				say(map[string]any{"type": "agent_settled", "aborted": false})
				continue
			}
			var verdict struct {
				Allow  bool
				Reason string
			}
			_ = json.Unmarshal([]byte(c.Value), &verdict) // cancelled: it is a no
			said := "si"
			if !verdict.Allow {
				said = "no:" + verdict.Reason
			}
			say(map[string]any{"type": "tool_execution_end", "toolCallId": "t", "toolName": "bash",
				"result": map[string]any{"content": "salida"}, "isError": !verdict.Allow})
			answer(fmt.Sprintf("fin%d:%s", asked, said))
			// what was queued meanwhile is delivered now, one at a time
			running = false
			for len(queued) > 0 {
				text := queued[0]
				queued = queued[1:]
				queue(queued)
				user(text)
				answer("eco:" + text)
			}
			say(map[string]any{"type": "agent_settled", "aborted": false})
		case "get_commands":
			respond(c.ID, map[string]any{"commands": []any{map[string]string{"name": "nxy-permisos", "source": "extension"}}})
		case "get_state":
			respond(c.ID, map[string]any{"model": model, "thinkingLevel": level, "sessionFile": os.Args[1] + ".jsonl"})
		case "get_available_models":
			respond(c.ID, map[string]any{"models": models})
		case "set_model":
			for _, m := range models {
				if m["id"] == c.ModelID {
					model = m
				}
			}
			// every model brings its own level, told before the response
			if level != "high" {
				level = "high"
				say(map[string]any{"type": "thinking_level_changed", "level": level})
			}
			respond(c.ID, nil)
		case "set_thinking_level":
			if c.Level != level {
				level = c.Level
				say(map[string]any{"type": "thinking_level_changed", "level": level})
			}
			respond(c.ID, nil)
		case "clear_queue":
			left := queued
			queued = []string{}
			queue(queued)
			respond(c.ID, map[string]any{"steering": left, "followUp": []string{}})
		case "abort":
			running = false
			say(map[string]any{"type": "agent_settled", "aborted": true})
			respond(c.ID, nil)
		case "prompt":
			switch {
			case running:
				respond(c.ID, map[string]any{"disposition": "queued"})
				queued = append(queued, c.Message)
				queue(queued)
			case c.Message == "limite":
				say(map[string]any{"type": "response", "id": c.ID, "success": false, "error": "429 rate limit exceeded"})
			case c.Message == "colgado":
				respond(c.ID, map[string]any{"disposition": "started"})
				say(map[string]any{"type": "agent_start"})
				user(c.Message)
				answer("colgadisimo")
				time.Sleep(5 * time.Minute)
			default:
				respond(c.ID, map[string]any{"disposition": "started"})
				say(map[string]any{"type": "agent_start"})
				user(c.Message)
				// "corre:x" asks permission for the command x, as the extension does
				if command, ok := strings.CutPrefix(c.Message, "corre:"); ok {
					asked++
					say(map[string]any{"type": "tool_execution_start", "toolCallId": "t", "toolName": "bash",
						"args": map[string]string{"command": command}})
					call, _ := json.Marshal(map[string]any{"id": "t", "tool": "bash", "input": map[string]string{"command": command}})
					say(map[string]any{"type": "extension_ui_request", "id": fmt.Sprintf("q%d", asked), "method": "input",
						"title": "nxy:permiso", "placeholder": string(call)})
					running = true // messages wait for the answer
					continue
				}
				if c.Message == "pregunta" {
					say(map[string]any{"type": "extension_ui_request", "id": "color", "method": "select",
						"title": "color", "options": []string{"rojo", "azul"}})
					continue
				}
				if c.Message == "largo" {
					answer("trabajando")
					running = true
					continue
				}
				answer("eco:" + strings.ReplaceAll(c.Message, "\n", "|"))
				say(map[string]any{"type": "agent_settled", "aborted": false})
			}
		default:
			respond(c.ID, nil)
		}
	}
}
