package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/kit"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/terminal"
)

// shellTestVar turns the test binary into nxy, or, run as node with the cli.js
// of a Pi, into a fake Pi. fakePiLockVar names a file that the fake keeps locked
// while it lives.
const (
	shellTestVar = "NXY_SHELL_TEST"
	// shellOutVar names a file that the output of nxy goes to, with its input
	// still on the terminal.
	shellOutVar   = "NXY_SHELL_TEST_OUT"
	fakePiLockVar = "NXY_SHELL_TEST_LOCK"
	// fakeMissingVar set makes the fake say that rg and fd are not there.
	fakeMissingVar = "NXY_SHELL_TEST_MISSING"
	// fakeBridgeVar set makes the fake use a model of the bridge; with
	// fakeBridgeOnly, it has no other.
	fakeBridgeVar  = "NXY_SHELL_TEST_BRIDGE"
	fakeBridgeOnly = "only"
	// fakeNoModelsVar set makes the fake have no models until signed in.
	fakeNoModelsVar = "NXY_SHELL_TEST_NO_MODELS"
	// fakeStoreVar is the folder of the fake programs: who ran them, what they
	// saved when signing in and, in fakeModeFile, how the next login goes.
	fakeStoreVar  = "NXY_SHELL_TEST_STORE"
	fakeModeFile  = "mode" // "", fakeModeFail or fakeModeWait
	fakeModeFail  = "fail"
	fakeModeWait  = "wait" // until a Ctrl+C
	fakeCallsFile = "calls.jsonl"
	// fakeSlowVar set makes the fake Pi wait for claude auth status to start
	// before it answers. With fakeSlowMeet, claude waits for Pi too; with
	// fakeSlowHang, it never answers and keeps fakeClaudeLock locked.
	fakeSlowVar    = "NXY_SHELL_TEST_SLOW"
	fakeSlowMeet   = "meet"
	fakeSlowHang   = "hang"
	fakeClaudeMark = "claude-started"
	fakePiMark     = "pi-started"
	fakeClaudeLock = "claude.lock"
	// fakeNPMVar makes the fake npm "fail" or "wait", leaving fakeNPMMark;
	// fakeSumVar is "name sum" of the fake archive of Node.
	fakeNPMVar  = "NXY_SHELL_TEST_NPM"
	fakeNPMMark = "npm-started"
	fakeSumVar  = "NXY_SHELL_TEST_SUM"
)

// fakeAppears waits for the file of the store, and says if it showed up.
func fakeAppears(name string) bool {
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if fakeSaved(name) {
			return true
		}
	}
	return false
}

// fakeSlowStatus is claude auth status when fakeSlowVar is set.
func fakeSlowStatus(slow string) int {
	if slow == fakeSlowHang {
		lock, err := platform.TryLock(fakeStore(fakeClaudeLock))
		if err != nil {
			return 1
		}
		defer lock.Unlock()
		_ = os.WriteFile(fakeStore(fakeClaudeMark), nil, 0o600)
		time.Sleep(5 * time.Minute)
		return 1
	}
	_ = os.WriteFile(fakeStore(fakeClaudeMark), nil, 0o600)
	if !fakeAppears(fakePiMark) {
		return 1
	}
	return 0
}

// fakeCall is one run of a fake program.
type fakeCall struct {
	Program     string // "pi", "pi auth" or "claude"
	Args        []string
	Dir, Config string // CLAUDE_CONFIG_DIR
	Brief       string // NXY_BRIEF
	Tools       string // NXY_TOOLS
	Review      string // NXY_WEB_REVIEW
	Searcher    string // NXY_WEB_SEARCHER
	Web         string // NXY_WEB
}

func fakeStore(name string) string { return filepath.Join(os.Getenv(fakeStoreVar), name) }

func fakeCalled(program string, args []string) {
	if os.Getenv(fakeStoreVar) == "" {
		return // nobody reads it
	}
	dir, _ := os.Getwd()
	b, _ := json.Marshal(fakeCall{program, args, dir, os.Getenv("CLAUDE_CONFIG_DIR"), os.Getenv("NXY_BRIEF"), os.Getenv("NXY_TOOLS"), os.Getenv("NXY_WEB_REVIEW"), os.Getenv("NXY_WEB_SEARCHER"), os.Getenv("NXY_WEB")})
	f, err := os.OpenFile(fakeStore(fakeCallsFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return // the test misses the line
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func fakeSaved(name string) bool {
	_, err := os.Stat(fakeStore(name))
	return err == nil
}

// fakeSignIn is the login of a provider: it asks for a key without echoing it and
// saves it under name, outside of nxy. It returns the exit code.
func fakeSignIn(name string) int {
	mode, _ := os.ReadFile(fakeStore(fakeModeFile))
	switch string(mode) {
	case fakeModeFail:
		fmt.Println("el programa falso falla")
		return 3
	case fakeModeWait:
		fmt.Println("esperando Ctrl+C")
		time.Sleep(time.Minute)
		return 1
	}
	term, err := terminal.Open(os.Stdin, os.Stdout)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Fprintf(term, "clave para %s: ", name)
	var key []byte
	for b := range term.Input() {
		key = append(key, b...)
		if bytes.ContainsAny(key, "\r\n\x03") {
			break
		}
	}
	if err := term.Close(); err != nil {
		fmt.Println(err)
		return 1
	}
	// read in raw mode, a Ctrl+C is no signal: pi auth login gives up with 1
	if bytes.ContainsRune(key, 3) {
		return 1
	}
	key, _, _ = bytes.Cut(key, []byte("\r"))
	if err := os.WriteFile(fakeStore(name), key, 0o600); err != nil {
		fmt.Println(err)
		return 1
	}
	fmt.Println("\r\nclave recibida")
	time.Sleep(2 * time.Second) // what is typed now is read by nobody
	return 0
}

// fakeClaudeProgram is claude auth login and claude auth status.
func fakeClaudeProgram(args []string) int {
	fakeCalled("claude", args)
	switch strings.Join(args, " ") {
	case "auth login":
		// as claude does with its folder
		if err := os.MkdirAll(os.Getenv("CLAUDE_CONFIG_DIR"), 0o700); err != nil {
			fmt.Println(err)
			return 1
		}
		return fakeSignIn("claude-in")
	case "auth status":
		if slow := os.Getenv(fakeSlowVar); slow != "" {
			return fakeSlowStatus(slow)
		}
		if fakeSaved("claude-in") {
			return 0
		}
	}
	return 1
}

func shellTestWanted() bool { return os.Getenv(shellTestVar) != "" }

// shellTestMain is the program the shell tests run.
func shellTestMain() {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "claude" {
		os.Exit(fakeClaudeProgram(os.Args[1:]))
	}
	// the node of a machine without one, and the one nxy installs there
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if name == "node" && len(os.Args) == 2 && os.Args[1] == "--version" {
		os.Exit(fakeNodeVersion())
	}
	if len(os.Args) > 2 && strings.HasSuffix(os.Args[1], "npm-cli.js") {
		os.Exit(fakeNPM(os.Args[2:]))
	}
	if len(os.Args) == 3 && strings.HasSuffix(os.Args[1], "cli.js") && os.Args[2] == "--version" {
		os.Exit(0)
	}
	// the sum of the fake archive of Node, instead of the one written in nxy
	if archive, sum, ok := strings.Cut(os.Getenv(fakeSumVar), " "); ok {
		shellKit = func(dir string) kit.Kit {
			k := kit.FromEnv(dir)
			k.Sums = map[string]string{archive: sum}
			return k
		}
	}
	if len(os.Args) > 1 && strings.HasSuffix(os.Args[1], "cli.js") {
		// pi auth login <provider> [flag]
		if args := os.Args[2:]; len(args) > 2 && args[0] == "auth" {
			fakeCalled("pi auth", args)
			os.Exit(fakeSignIn("key-" + args[2]))
		}
		fakeCalled("pi", os.Args[2:])
		fakeShellPi()
		return
	}
	enableCtrlC() // the programs it runs inherit it
	if path := os.Getenv(shellOutVar); path != "" {
		f, err := os.Create(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Stdout = f
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// installFakePi leaves a Pi that Locate finds: a node in the PATH, which is this
// binary, and a cli.js with its package.json. Next to the node there is a claude,
// first in the PATH, so that no test runs the real one. It returns the lock of the
// fake.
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
	node, claude := filepath.Join(root, "bin", "node"), filepath.Join(root, "bin", "claude")
	if runtime.GOOS == "windows" {
		node, claude = node+".exe", claude+".exe"
	}
	if err := os.MkdirAll(filepath.Dir(node), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{node, claude} {
		if err := os.Link(self, path); err != nil {
			copyExecutable(t, self, path)
		}
	}
	t.Setenv(fakeStoreVar, t.TempDir())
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

// fakeImage is an image as a message brings it to Pi.
type fakeImage struct {
	Data     []byte // in base64 on the wire
	MimeType string
}

// fakeArrived says the sizes of the images, in their order, empty without them.
func fakeArrived(images []fakeImage) string {
	if len(images) == 0 {
		return ""
	}
	said := " llegaron"
	for _, i := range images {
		c, _, err := image.DecodeConfig(bytes.NewReader(i.Data))
		if err != nil {
			return said + " rotas"
		}
		said += fmt.Sprintf(" %dx%d", c.Width, c.Height)
	}
	return said
}

// The calls of the fake to the tools of nxy, by the message that makes them.
var fakeNxyCalls = map[string]struct {
	tool  string
	input map[string]any
}{
	"decidir": {"nxy_ask", map[string]any{"question": "¿Qué base usamos?", "options": []map[string]string{
		{"label": "SQLite", "about": "Un archivo solo"},
		{"label": "Postgres", "about": "Un servidor aparte"},
	}}},
	"tareas": {"nxy_tasks", map[string]any{"tasks": []map[string]string{
		{"text": "leer el código", "state": "done"},
		{"text": "escribir la prueba", "state": "in_progress"},
		{"text": "correr el CI", "state": "pending"},
	}}},
}

// fakeRepeated is the command that "repite" runs over and over.
const fakeRepeated = "go test ./carrito"

// fakeShellPi speaks the RPC of Pi. "largo" starts a turn that goes on until it
// is stopped or "termina" comes into it, "colgado" stops reading, "pregunta" asks
// to choose a color, "limite" is rejected by a usage limit, "falla" is a turn
// that fails the first time, "lee" answers with what it thought, a command of a
// long output and a block of code, "decidir" asks with nxy_ask, "tareas" keeps a
// list with nxy_tasks and goes on as "largo", "repite" runs a command that fails
// until it is not let, compact sums up, and any other message is echoed. Uno
// takes images and Dos does not; a message with images comes back with them, and
// the echo says their sizes in the order they arrived.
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
	if os.Getenv(fakeSlowVar) != "" {
		_ = os.WriteFile(fakeStore(fakePiMark), nil, 0o600)
		if !fakeAppears(fakeClaudeMark) {
			fmt.Fprintln(os.Stderr, "claude did not start along")
			os.Exit(1)
		}
	}
	say := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Println(string(b))
	}
	respond := func(id string, data any) {
		say(map[string]any{"type": "response", "id": id, "success": true, "data": data})
	}
	queued, later := []string{}, []string{} // of the turn that goes on and for after it
	queue := func() {
		say(map[string]any{"type": "queue_update", "steering": queued, "followUp": later})
	}
	// user delivers a message of the person, with its images if it has any
	user := func(text string, images ...fakeImage) {
		var content any = text
		if len(images) > 0 {
			blocks := []any{map[string]any{"type": "text", "text": text}}
			for _, i := range images {
				blocks = append(blocks, map[string]any{"type": "image", "data": i.Data, "mimeType": i.MimeType})
			}
			content = blocks
		}
		say(map[string]any{"type": "message_start", "message": map[string]any{"role": "user", "content": content}})
	}
	answer := func(text string) {
		say(map[string]any{"type": "message_start", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "pending"}})
		say(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": "text_delta", "contentIndex": 0, "delta": text}})
	}
	models := []map[string]any{
		{"provider": "falso", "id": "uno", "name": "Uno", "contextWindow": 1000, "input": []string{"text", "image"}},
		{"provider": "otro", "id": "dos", "name": "Dos", "contextWindow": 1000, "input": []string{"text"}},
	}
	if os.Getenv(fakeBridgeVar) != "" {
		models[0]["provider"] = "claude-bridge"
	}
	if os.Getenv(fakeBridgeVar) == fakeBridgeOnly {
		models = models[:1]
	}
	// the bridge of nxy was given to it as an extension
	loaded := slices.ContainsFunc(os.Args, func(a string) bool { return strings.Contains(a, "pi-claude-bridge") })
	var model map[string]any
	if os.Getenv(fakeNoModelsVar) != "" {
		models = []map[string]any{}
	} else {
		model = models[0]
	}
	if loaded {
		models = append(models, map[string]any{"provider": "claude-bridge", "id": "puenteado", "name": "Puenteado", "contextWindow": 1000})
	}
	added := false // the model of "nuevo"
	level := "off"
	running := false
	asked, failed := 0, false
	reviewed := "" // the command whose permission was asked last
	// deliver gives what was queued, one at a time, the follow-ups at the end
	deliver := func() {
		running = false
		for _, list := range []*[]string{&queued, &later} {
			for len(*list) > 0 {
				text := (*list)[0]
				*list = (*list)[1:]
				queue()
				user(text)
				answer("eco:" + text)
			}
		}
		say(map[string]any{"type": "agent_settled", "aborted": false})
	}
	update := func(kind string, index int, delta string) {
		say(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]any{"type": kind, "contentIndex": index, "delta": delta}})
	}
	// consult asks nxy whether a command runs, as the extension does
	consult := func(request, call, command string) {
		args := map[string]string{"command": command}
		say(map[string]any{"type": "tool_execution_start", "toolCallId": call, "toolName": "bash", "args": args})
		asked, _ := json.Marshal(map[string]any{"id": call, "tool": "bash", "input": args})
		say(map[string]any{"type": "extension_ui_request", "id": request, "method": "input",
			"title": "nxy:permiso", "placeholder": string(asked)})
	}
	tries := 0 // of the command that repeats
	again := func() {
		tries++
		consult(fmt.Sprintf("rep%d", tries), fmt.Sprintf("r%d", tries), fakeRepeated)
	}
	if os.Getenv(fakeMissingVar) != "" { // as the extension says it
		say(map[string]any{"type": "extension_ui_request", "id": "p1", "method": "setStatus",
			"statusKey": "nxy:faltan", "statusText": `["rg","fd"]`})
	}
	// as the wrapper of the web says of a copy that does not load
	if data, err := os.ReadFile(os.Getenv("NXY_WEB_ENTRY")); err == nil && strings.Contains(string(data), "roto") {
		say(map[string]any{"type": "extension_ui_request", "id": "w1", "method": "setStatus",
			"statusKey": "nxy:web", "statusText": "Cannot find module 'x'"})
	}
	in := json.NewDecoder(os.Stdin)
	for {
		var c struct {
			ID, Type, Message, Value, ModelID, Level, StreamingBehavior string
			Images                                                      []fakeImage
		}
		if in.Decode(&c) != nil {
			return
		}
		switch c.Type {
		case "extension_ui_response":
			if c.ID == "recorte" { // without a value the output stays as it is
				said := "enteras"
				if c.Value != "" {
					said = "recortadas"
				}
				say(map[string]any{"type": "tool_execution_end", "toolCallId": "larga", "toolName": "bash",
					"result": map[string]any{"content": "salida"}, "isError": false})
				answer("llegan " + said)
				say(map[string]any{"type": "agent_settled", "aborted": false})
				running = false
				continue
			}
			if c.ID == "color" {
				answer("elegido:" + c.Value)
				say(map[string]any{"type": "agent_settled", "aborted": false})
				continue
			}
			if call, ok := fakeNxyCalls[c.ID]; ok {
				var reply struct {
					Text   string
					Failed bool
				}
				_ = json.Unmarshal([]byte(c.Value), &reply)
				say(map[string]any{"type": "tool_execution_end", "toolCallId": c.ID, "toolName": call.tool,
					"result": map[string]any{"content": reply.Text}, "isError": reply.Failed})
				switch {
				case c.ID == "decidir":
					answer("dicho:" + reply.Text)
					deliver()
				case strings.Contains(reply.Text, "1 de 3"):
					answer("anotado") // and the turn goes on
				default:
					answer("sin anotar:" + reply.Text)
				}
				continue
			}
			var verdict struct {
				Allow  bool
				Reason string
				Review *struct{ ID string }
			}
			_ = json.Unmarshal([]byte(c.Value), &verdict) // cancelled: it is a no
			// in Auto the command is reviewed: the one "no" was not asked for
			if verdict.Review != nil {
				text := `{"decision":"allow","reason":"ok"}`
				if reviewed == "no" {
					text = `{"decision":"ask","reason":"no lo pediste"}`
				}
				sent, _ := json.Marshal(map[string]any{"id": verdict.Review.ID, "message": map[string]any{
					"role": "assistant", "content": []any{map[string]string{"type": "text", "text": text}}, "stopReason": "stop"}})
				say(map[string]any{"type": "extension_ui_request", "id": fmt.Sprintf("v%d", asked), "method": "input",
					"title": "nxy:revision", "placeholder": string(sent)})
				continue
			}
			if strings.HasPrefix(c.ID, "rep") {
				say(map[string]any{"type": "tool_execution_end", "toolCallId": fmt.Sprintf("r%d", tries), "toolName": "bash",
					"result": map[string]any{"content": "FALLA"}, "isError": true})
				if verdict.Allow {
					again()
					continue
				}
				// the reason ends with what the person said
				_, told, _ := strings.Cut(verdict.Reason, "pruebes esto: ")
				answer("probar:" + told)
				deliver()
				continue
			}
			said := "si"
			if !verdict.Allow {
				said = "no:" + verdict.Reason
			}
			say(map[string]any{"type": "tool_execution_end", "toolCallId": "t", "toolName": "bash",
				"result": map[string]any{"content": "salida"}, "isError": !verdict.Allow})
			answer(fmt.Sprintf("fin%d:%s", asked, said))
			deliver() // what was queued meanwhile
		case "get_commands":
			respond(c.ID, map[string]any{"commands": []any{map[string]string{"name": "nxy-permissions", "source": "extension"}}})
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
			left, after := queued, later
			queued, later = []string{}, []string{}
			queue()
			respond(c.ID, map[string]any{"steering": left, "followUp": after})
		case "compact":
			say(map[string]any{"type": "compaction_start", "reason": "manual"})
			say(map[string]any{"type": "compaction_end", "reason": "manual", "aborted": false, "result": map[string]any{"summary": "resumen de lo hablado"}})
			respond(c.ID, map[string]any{"summary": "resumen de lo hablado"})
		case "abort":
			running = false
			say(map[string]any{"type": "agent_settled", "aborted": true})
			respond(c.ID, nil)
		case "prompt":
			// the command of the extension: it lists the providers, reading first
			// the one named
			if id, ok := strings.CutPrefix(c.Message, "/nxy-providers"); ok {
				id = strings.TrimSpace(id)
				if id == "nuevo" && fakeSaved("key-nuevo") && !added {
					added = true
					models = append(models, map[string]any{"provider": "nuevo", "id": "tres", "name": "Tres", "contextWindow": 1000})
				}
				list := []map[string]any{
					{"id": "falso", "name": "Falso", "ready": os.Getenv(fakeNoModelsVar) == "", "key": true},
					{"id": "nuevo", "name": "Nuevo", "ready": added, "account": true, "key": true},
				}
				if loaded || os.Getenv(fakeBridgeVar) != "" {
					list = append(list, map[string]any{"id": "claude-bridge", "name": "claude-bridge", "ready": true, "account": true})
				}
				b, _ := json.Marshal(list)
				say(map[string]any{"type": "extension_ui_request", "id": "l", "method": "setStatus",
					"statusKey": "nxy:providers", "statusText": string(b)})
				respond(c.ID, nil)
				continue
			}
			switch {
			case running:
				respond(c.ID, map[string]any{"disposition": "queued"})
				if c.StreamingBehavior == "followUp" {
					later = append(later, c.Message)
				} else {
					queued = append(queued, c.Message)
				}
				queue()
				if c.Message == "termina" {
					deliver()
				}
			// an expired session, until signed in again
			case c.Message == "expirada" && !fakeSaved("key-falso"):
				say(map[string]any{"type": "response", "id": c.ID, "success": false, "error": "401 OAuth token has expired"})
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
				user(c.Message, c.Images...)
				// "corre:x" asks permission for the command x, as the extension does
				if command, ok := strings.CutPrefix(c.Message, "corre:"); ok {
					asked++
					reviewed = command
					say(map[string]any{"type": "tool_execution_start", "toolCallId": "t", "toolName": "bash",
						"args": map[string]string{"command": command}})
					call, _ := json.Marshal(map[string]any{"id": "t", "tool": "bash", "input": map[string]string{"command": command}})
					say(map[string]any{"type": "extension_ui_request", "id": fmt.Sprintf("q%d", asked), "method": "input",
						"title": "nxy:permiso", "placeholder": string(call)})
					running = true // messages wait for the answer
					continue
				}
				if call, ok := fakeNxyCalls[c.Message]; ok {
					if !strings.Contains(os.Getenv("NXY_TOOLS"), `"`+call.tool+`"`) {
						answer("sin la herramienta " + call.tool)
						say(map[string]any{"type": "agent_settled", "aborted": false})
						continue
					}
					say(map[string]any{"type": "tool_execution_start", "toolCallId": c.Message, "toolName": call.tool, "args": call.input})
					asked, _ := json.Marshal(map[string]any{"id": c.Message, "tool": call.tool, "input": call.input})
					say(map[string]any{"type": "extension_ui_request", "id": c.Message, "method": "input",
						"title": "nxy:memoria", "placeholder": string(asked)})
					running = true // messages wait
					continue
				}
				// "recorta" runs a command of a long output and sends it to nxy,
				// as the extension does
				if c.Message == "recorta" {
					running = true
					args := map[string]string{"command": "make"}
					say(map[string]any{"type": "tool_execution_start", "toolCallId": "larga", "toolName": "bash", "args": args})
					output, _ := json.Marshal(map[string]any{"id": "larga", "input": args,
						"output": "ERROR no compila\n" + strings.Repeat("un paso de la construcción\n", 300)})
					say(map[string]any{"type": "extension_ui_request", "id": "recorte", "method": "input",
						"title": "nxy:recorte", "placeholder": string(output)})
					continue
				}
				if c.Message == "repite" {
					running, tries = true, 0
					again()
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
				if c.Message == "falla" && !failed {
					failed = true
					say(map[string]any{"type": "message_start", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "pending"}})
					say(map[string]any{"type": "message_end", "message": map[string]any{"role": "assistant", "content": []any{},
						"stopReason": "error", "errorMessage": "fallo falso"}})
					say(map[string]any{"type": "agent_settled", "aborted": false})
					continue
				}
				if c.Message == "lee" {
					say(map[string]any{"type": "message_start", "message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "pending"}})
					update("thinking_delta", 0, "razono en secreto")
					say(map[string]any{"type": "tool_execution_start", "toolCallId": "filas", "toolName": "bash",
						"args": map[string]string{"command": "cuenta"}})
					var rows []string
					for i := range 10 {
						rows = append(rows, fmt.Sprintf("fila%02d", i+1))
					}
					say(map[string]any{"type": "tool_execution_end", "toolCallId": "filas", "toolName": "bash",
						"result": map[string]any{"content": strings.Join(rows, "\n")}, "isError": false})
					answer("```go\nfunc codigo() {}\n```")
					say(map[string]any{"type": "agent_settled", "aborted": false})
					continue
				}
				answer("eco:" + strings.ReplaceAll(c.Message, "\n", "|") + fakeArrived(c.Images))
				say(map[string]any{"type": "agent_settled", "aborted": false})
			}
		default:
			respond(c.ID, nil)
		}
	}
}
