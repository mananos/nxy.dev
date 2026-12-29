package pi

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// With fakeVar set the test binary is a fake Pi: it speaks RPC on its pipes and
// what it does is chosen by the text of each message. fakeLogVar names the file
// where it records its arguments and the commands it receives.
const (
	fakeVar    = "NXY_FAKE_PI"
	fakeLogVar = "NXY_FAKE_PI_LOG"
	// fakeSessionVar names the session file the fake reports for a new one.
	fakeSessionVar = "NXY_FAKE_PI_SESSION"
	// fakeModeVar set to "mudo" leaves the fake without answering get_state.
	fakeModeVar = "NXY_FAKE_PI_MODE"
	// fakeExtensionVar names a file that says what is wrong with the extension
	// of permissions: "ausente" leaves it out of get_commands and "rota" ends
	// the fake as Pi ends on an extension it cannot load. No file, nothing.
	fakeExtensionVar = "NXY_FAKE_PI_EXTENSION"
	// fakeProbeVar makes the fake run rg by its bare name when it starts, and
	// then log probed. plantedMark is what a planted rg leaves in its folder.
	fakeProbeVar = "NXY_FAKE_PI_PROBE"
	probed       = "sonda"
	plantedMark  = "rg-ejecutado"
	// fakeReviewVar names a file with the fakeReview the fake answers each review
	// with; no file, a yes.
	fakeReviewVar = "NXY_FAKE_PI_REVIEW"
)

// fakeReview is what the model that reviews answers. With Hold the answer waits
// for a set_thinking_level "revisa".
type fakeReview struct {
	Text   string   `json:"text"`
	Stop   string   `json:"stop"`
	Cost   *float64 `json:"cost"`
	Late   bool     `json:"late"` // cut at the deadline: what it spent comes after
	Failed bool     `json:"failed"`
	Hold   bool     `json:"hold"`
}

func readReview() fakeReview {
	cost := 0.25
	r := fakeReview{Text: `{"decision":"allow","reason":"ok"}`, Stop: "stop", Cost: &cost}
	if b, err := os.ReadFile(os.Getenv(fakeReviewVar)); err == nil {
		r = fakeReview{}
		if err := json.Unmarshal(b, &r); err != nil {
			panic(err)
		}
	}
	return r
}

// answerReview does what the extension does with an order of review: the request
// of number n that carries what the model said.
func answerReview(n int, order string) {
	r := readReview()
	usage := map[string]any{"input": 10, "output": 5}
	if r.Cost != nil {
		usage["cost"] = map[string]any{"total": *r.Cost}
	}
	message := map[string]any{
		"role": "assistant", "content": []any{map[string]string{"type": "text", "text": r.Text}},
		"stopReason": r.Stop, "provider": "anthropic", "model": "opus", "api": "anthropic-messages", "usage": usage,
	}
	reply := map[string]any{"id": order, "message": message}
	if r.Late {
		reply = map[string]any{"id": order, "late": true}
	}
	if r.Failed {
		reply = map[string]any{"id": order, "failed": true}
	}
	placeholder, _ := json.Marshal(reply)
	request, _ := json.Marshal(map[string]any{
		"type": "extension_ui_request", "id": "v" + strconv.Itoa(n), "method": "input",
		"title": "nxy:revision", "placeholder": string(placeholder),
	})
	if r.Late { // twice: it counts only once
		spent, _ := json.Marshal(map[string]any{"id": order, "message": message})
		status, _ := json.Marshal(map[string]any{
			"type": "extension_ui_request", "id": "g" + strconv.Itoa(n), "method": "setStatus",
			"statusKey": "nxy:gasto", "statusText": string(spent),
		})
		say(string(status), string(status))
	}
	say(string(request))
}

func TestMain(m *testing.M) {
	// a copy of the test binary planted in a folder as rg.exe leaves a mark
	if strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe") == "rg" {
		_ = os.WriteFile(plantedMark, nil, 0o644)
		return
	}
	// and one as claude, the fake of the program of the bridge
	if strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe") == "claude" {
		fakeClaude()
		return
	}
	switch os.Getenv(fakeVar) {
	case "":
	case "sleep": // the grandchild of the fake
		time.Sleep(5 * time.Minute)
		return
	default:
		fakePi()
		return
	}
	// the sessions write the extension of permissions in the folder of nxy
	home, err := os.MkdirTemp("", "nxy-home")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("NXY_HOME", home)
	// nor the bridge the Pi of the machine may have
	_ = os.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, "agente"))
	// no test reaches the claude of the machine: the fake goes first in PATH
	if err := plantClaude(filepath.Join(home, "bin")); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// fakeClaudeVar makes the fake claude say it is signed out ("fuera") or never
// answer ("cuelga"); fakeClaudeLogVar names the file where it records its runs.
const (
	fakeClaudeVar    = "NXY_FAKE_CLAUDE"
	fakeClaudeLogVar = "NXY_FAKE_CLAUDE_LOG"
)

// fakeMeetVar names a folder where the fake Pi and the fake claude leave a mark
// when they start: neither goes on until it sees the one of the other.
// fakeClaudeLockVar names a file the fake claude keeps locked while it lives.
const (
	fakeMeetVar       = "NXY_FAKE_MEET"
	fakeClaudeLockVar = "NXY_FAKE_CLAUDE_LOCK"
	lockTaken         = ".tomado"
)

func meet(me, other string) bool {
	dir := os.Getenv(fakeMeetVar)
	if dir == "" {
		return true
	}
	_ = os.WriteFile(filepath.Join(dir, me), nil, 0o644)
	return appears(filepath.Join(dir, other))
}

// appears waits for the file, and says if it showed up.
func appears(path string) bool {
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

// claudeRun is one run of the fake claude.
type claudeRun struct {
	Args   []string `json:"args"`
	Dir    string   `json:"dir"`
	Config string   `json:"config"` // CLAUDE_CONFIG_DIR
}

func fakeClaude() {
	if path := os.Getenv(fakeClaudeLogVar); path != "" {
		dir, _ := os.Getwd()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			panic(err)
		}
		_ = json.NewEncoder(f).Encode(claudeRun{os.Args[1:], dir, os.Getenv("CLAUDE_CONFIG_DIR")})
		_ = f.Close()
	}
	if !meet("claude", "pi") {
		os.Exit(1)
	}
	// held while it lives, and then the mark says that it is
	if path := os.Getenv(fakeClaudeLockVar); path != "" {
		lock, err := platform.TryLock(path)
		if err != nil {
			panic(err)
		}
		defer lock.Unlock()
		_ = os.WriteFile(path+lockTaken, nil, 0o644)
	}
	switch os.Getenv(fakeClaudeVar) {
	case "fuera":
		os.Exit(1)
	case "cuelga":
		time.Sleep(5 * time.Minute)
	}
}

func plantClaude(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), binary, 0o755); err != nil {
		return err
	}
	return os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeImage is an image of a command, or of a message of Pi.
type fakeImage struct {
	Type     string `json:"type"`
	Data     []byte `json:"data"`
	MimeType string `json:"mimeType"`
}

// shrunkNote is what Pi adds to a message whose image it shrank.
const shrunkNote = "\n\n[Image: original 4000x100, displayed at 2000x50. Multiply coordinates by 2.00 to map to original image.]"

// fakeEntry is one line of the log of the fake.
type fakeEntry struct {
	Argv      []string `json:"argv,omitempty"`
	Providers string   `json:"providers,omitempty"` // NXY_PROVIDERS
	Words     string   `json:"words,omitempty"`     // NXY_WORDS
	Brief     string   `json:"brief,omitempty"`     // NXY_BRIEF
	Tools     string   `json:"tools,omitempty"`     // NXY_TOOLS
	// what the search of the web is given
	WebEntry      string      `json:"webEntry,omitempty"`  // NXY_WEB_ENTRY
	WebCache      string      `json:"webCache,omitempty"`  // PI_WEB_ACCESS_CACHE_ROOT
	WebOff        string      `json:"webOff,omitempty"`    // NXY_WEB
	Cookies       string      `json:"cookies,omitempty"`   // PI_ALLOW_BROWSER_COOKIES
	Retrieval     string      `json:"retrieval,omitempty"` // PI_WEB_ACCESS_RETRIEVAL_ONLY
	Type          string      `json:"type,omitempty"`
	Images        []fakeImage `json:"images,omitempty"`
	Message       string      `json:"message,omitempty"`
	StreamingMode string      `json:"streamingBehavior,omitempty"`
	ID            string      `json:"id,omitempty"`
	// of set_model and set_thinking_level
	Provider string `json:"provider,omitempty"`
	ModelID  string `json:"modelId,omitempty"`
	Level    string `json:"level,omitempty"`
	// of an extension_ui_response
	Value     *string `json:"value,omitempty"`
	Confirmed *bool   `json:"confirmed,omitempty"`
	Cancelled bool    `json:"cancelled,omitempty"`
	// of compact
	CustomInstructions string `json:"customInstructions,omitempty"`
}

func fakeLog(e fakeEntry) {
	f, err := os.OpenFile(os.Getenv(fakeLogVar), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	_ = json.NewEncoder(f).Encode(e)
}

func say(records ...string) {
	for _, r := range records {
		fmt.Println(r)
	}
}

func respond(id string, data any) {
	b, _ := json.Marshal(map[string]any{"type": "response", "id": id, "success": true, "data": data})
	say(string(b))
}

func disposition(id, d string) { respond(id, map[string]string{"disposition": d}) }

func userMessage(text string, images ...fakeImage) string {
	var content any = text
	if len(images) > 0 { // as Pi delivers them
		if strings.HasPrefix(text, "achicada") {
			text += shrunkNote
		}
		blocks := []any{map[string]string{"type": "text", "text": text}}
		for _, i := range images {
			blocks = append(blocks, i)
		}
		content = blocks
	}
	quoted, _ := json.Marshal(content)
	return `{"type":"message_start","message":{"role":"user","content":` + string(quoted) + `}}`
}

// fakeModels is what the fake has configured, and the levels of each one.
var fakeModels = []struct {
	Provider      string `json:"provider"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	levels        []string
	own           string   // the level the model brings
	Input         []string `json:"input,omitempty"` // only in some modes
}{
	{"anthropic", "opus", "Opus", 200000, []string{"off", "low", "high"}, "high", nil},
	{"anthropic", "sonnet", "Sonnet", 200000, []string{"off", "low", "high"}, "off", nil},
	{"otro", "casa/chico", "Chico", 0, []string{"off"}, "off", nil},
}

func fakePi() {
	fakeLog(fakeEntry{Argv: os.Args[1:], Providers: os.Getenv("NXY_PROVIDERS"), Words: os.Getenv("NXY_WORDS"), Brief: os.Getenv("NXY_BRIEF"), Tools: os.Getenv("NXY_TOOLS"),
		WebEntry: os.Getenv("NXY_WEB_ENTRY"), WebCache: os.Getenv("PI_WEB_ACCESS_CACHE_ROOT"), WebOff: os.Getenv("NXY_WEB"),
		Cookies: os.Getenv("PI_ALLOW_BROWSER_COOKIES"), Retrieval: os.Getenv("PI_WEB_ACCESS_RETRIEVAL_ONLY")})
	if os.Getenv(fakeProbeVar) != "" { // as Pi probes for a program it needs
		_ = exec.Command("cmd", "/c", "rg", "--version").Run()
		fakeLog(fakeEntry{Type: probed})
	}
	if !meet("pi", "claude") {
		fmt.Fprintln(os.Stderr, "claude did not start along")
		os.Exit(1)
	}
	models := fakeModels
	switch os.Getenv(fakeModeVar) {
	case "con imágenes": // the third one does not tell
		models = slices.Clone(models)
		models[0].Input, models[1].Input = []string{"text", "image"}, []string{"text"}
	case "sin ojos":
		models = slices.Clone(models)
		models[0].Input = []string{"text"}
	case "sin modelos":
		models = models[:0]
	case "puente":
		bridged := models[0]
		bridged.Provider = "claude-bridge"
		models = append(models, bridged)
	case "solo puente":
		bridged := models[0]
		bridged.Provider = "claude-bridge"
		models = append(models[:0:0], bridged)
	}
	sessionFile := "/sesiones/uno.jsonl"
	if f := os.Getenv(fakeSessionVar); f != "" {
		sessionFile = f
	}
	for i, a := range os.Args {
		if a == "--session" && i+1 < len(os.Args) {
			sessionFile = os.Args[i+1]
		}
	}
	extension := ""
	if i := slices.Index(os.Args, "--extension"); i >= 0 && i+1 < len(os.Args) {
		extension = os.Args[i+1]
	}
	wrong, _ := os.ReadFile(os.Getenv(fakeExtensionVar))
	if string(wrong) == "rota" {
		fmt.Fprintf(os.Stderr, "Error: Failed to load extension %q: ParseError\n", extension)
		os.Exit(1)
	}
	asks := 0 // permissions asked
	running := false
	chosen, level := 0, "high"
	// usage is what get_session_stats says of the context.
	usage := map[string]any{"tokens": 1234, "contextWindow": 200000, "percent": 0.6}
	// stopping is the scenario of the turn that waits to be stopped, and
	// prompt the id of its message.
	stopping, prompt := "", ""
	var queue *fakeQueue             // nil until the message "cola"
	muted := false                   // the mute read of the providers went by
	unanswered := 0                  // questions of a turn that settles once all are answered
	runningCall := ""                // tool call that ends once its permission is answered
	memoryCall, memoryName := "", "" // tool call that ends with what nxy answers of a tool of its own
	var steps []fakeStep             // those of "pasos" that did not end
	trimming := false                // the first of them waits for its output to be trimmed
	var next []fakeStep              // those of "seguidas" still to be asked for
	var held []string                // the reviews that wait to be answered
	reviews := 0
	stepID := func() string { return "llamada-" + strconv.Itoa(asks) }
	// nextStep starts the first of steps and asks permission for it
	nextStep := func() {
		asks++
		begin, _ := json.Marshal(map[string]any{
			"type": "tool_execution_start", "toolCallId": stepID(), "toolName": steps[0].Tool, "args": steps[0].Input,
		})
		placeholder, _ := json.Marshal(map[string]any{"id": stepID(), "tool": steps[0].Tool, "input": steps[0].Input})
		request, _ := json.Marshal(map[string]any{
			"type": "extension_ui_request", "id": "p" + strconv.Itoa(asks), "method": "input",
			"title": "nxy:permiso", "placeholder": string(placeholder),
		})
		say(string(begin), string(request))
	}
	// startStep asks for a step that does not end
	startStep := func(step fakeStep) {
		asks++
		begin, _ := json.Marshal(map[string]any{
			"type": "tool_execution_start", "toolCallId": stepID(), "toolName": step.Tool, "args": step.Input,
		})
		placeholder, _ := json.Marshal(map[string]any{"id": stepID(), "tool": step.Tool, "input": step.Input})
		request, _ := json.Marshal(map[string]any{
			"type": "extension_ui_request", "id": "p" + strconv.Itoa(asks), "method": "input",
			"title": "nxy:permiso", "placeholder": string(placeholder),
		})
		say(string(begin), string(request))
	}
	if os.Getenv(fakeModeVar) == "sin programas" { // as the extension says it
		say(`{"type":"extension_ui_request","id":"p1","method":"setStatus","statusKey":"nxy:faltan","statusText":"[\"rg\",\"fd\"]"}`)
	}
	// threshold says, as the extension does, when Pi would sum up with the
	// chosen model, in the modes that start with "umbral".
	if os.Getenv(fakeModeVar) == "web rota" { // as the wrapper of the web says it
		say(`{"type":"extension_ui_request","id":"w1","method":"setStatus","statusKey":"nxy:web","statusText":"Cannot find module 'x'"}`)
	}
	threshold := func() {
		mode := os.Getenv(fakeModeVar)
		if !strings.HasPrefix(mode, "umbral") || chosen >= len(models) {
			return
		}
		m := models[chosen]
		reserve := 16384
		if m.ID == "sonnet" {
			reserve = 20000
		}
		if mode == "umbral enorme" {
			reserve = 300000
		}
		of := m.Provider + "/" + m.ID
		if mode == "umbral ajeno" {
			of = "lejos/otro"
		}
		text, _ := json.Marshal(map[string]any{"model": of, "reserve": reserve, "enabled": mode != "umbral apagado"})
		if mode == "umbral roto" {
			text = []byte("roto")
		}
		status, _ := json.Marshal(map[string]any{
			"type": "extension_ui_request", "id": "um", "method": "setStatus",
			"statusKey": "nxy:compaction", "statusText": string(text),
		})
		say(string(status))
	}
	threshold()
	// The limit of a scanner is far above what the tests send.
	in := json.NewDecoder(os.Stdin)
	for {
		var c fakeEntry
		if in.Decode(&c) != nil {
			return // stdin closed
		}
		fakeLog(c)
		if c.Type == "extension_ui_response" && c.Value != nil {
			var v struct {
				Review *struct {
					ID string `json:"id"`
				} `json:"review"`
			}
			if json.Unmarshal([]byte(*c.Value), &v) == nil && v.Review != nil {
				if readReview().Hold {
					held = append(held, v.Review.ID)
				} else {
					reviews++
					answerReview(reviews, v.Review.ID)
				}
				continue
			}
		}
		if c.Type == "set_thinking_level" && c.Level == "revisa" {
			respond(c.ID, nil)
			for _, order := range slices.Backward(held) {
				reviews++
				answerReview(reviews, order)
			}
			held = nil
			continue
		}
		if len(held) > 0 && (c.Type == "prompt" || c.Type == "steer") {
			disposition(c.ID, "queued")
			continue
		}
		if queue != nil && queue.take(c) {
			continue
		}
		switch c.Type {
		case "get_commands":
			commands := []map[string]string{}
			if _, err := os.Stat(extension); err == nil && string(wrong) != "ausente" {
				commands = append(commands, map[string]string{"name": "nxy-permissions", "source": "extension", "description": "pide permiso"},
					map[string]string{"name": "nxy-providers", "source": "extension"})
			}
			respond(c.ID, map[string]any{"commands": commands})
			continue
		case "get_state":
			if os.Getenv(fakeModeVar) != "mudo" {
				var model any // null without any configured
				if chosen < len(models) {
					model = models[chosen]
				}
				respond(c.ID, map[string]any{
					"model":         model,
					"thinkingLevel": level,
					"sessionFile":   sessionFile,
				})
			}
			continue
		case "get_available_models":
			respond(c.ID, map[string]any{"models": models})
			continue
		case "set_model":
			found := false
			for i, m := range models {
				if m.Provider == c.Provider && m.ID == c.ModelID {
					chosen, found = i, true
				}
			}
			if !found {
				say(`{"type":"response","id":"` + c.ID + `","success":false,"error":"Model not found"}`)
				continue
			}
			// as Pi: the level of the model, told before the response
			if own := models[chosen].own; own != level {
				level = own
				say(`{"type":"thinking_level_changed","level":"` + level + `"}`)
			}
			threshold()
			respond(c.ID, models[chosen])
			continue
		case "set_thinking_level":
			if c.Level != level {
				level = c.Level
				say(`{"type":"thinking_level_changed","level":"` + level + `"}`)
			}
			respond(c.ID, nil)
			continue
		case "get_available_thinking_levels":
			respond(c.ID, map[string]any{"levels": models[chosen].levels})
			continue
		case "get_session_stats":
			respond(c.ID, map[string]any{"contextUsage": usage})
			continue
		}
		if c.Type == "compact" {
			const began = `{"type":"compaction_start","reason":"manual"}`
			switch c.CustomInstructions {
			case "nada":
				const why = "Nothing to compact (session too small)"
				say(began, `{"type":"compaction_end","reason":"manual","aborted":false,"errorMessage":"Compaction failed: `+why+`"}`,
					`{"type":"response","id":"`+c.ID+`","success":false,"error":"`+why+`"}`)
			case "frenado":
				say(began)
				stopping, prompt = "resumiendo", c.ID
			default:
				say(began, `{"type":"compaction_end","reason":"manual","aborted":false,"result":{"summary":"resumen"}}`)
				respond(c.ID, map[string]any{"summary": "resumen"})
			}
			continue
		}
		if c.Type == "clear_queue" || c.Type == "abort" {
			stopping = fakeStop(stopping, prompt, c)
			continue
		}
		if c.Type == "extension_ui_response" {
			if len(steps) > 0 {
				var v verdict
				if c.Value != nil {
					_ = json.Unmarshal([]byte(*c.Value), &v)
				}
				out, failed := v.Reason, true
				if trimming { // without a value the output stays as it is
					var reply struct {
						Text string `json:"text"`
					}
					out, failed, trimming = steps[0].Out, steps[0].Failed, false
					if c.Value != nil && json.Unmarshal([]byte(*c.Value), &reply) == nil {
						out = reply.Text
					}
				} else if v.Allow {
					out, failed = steps[0].Out, steps[0].Failed
					if steps[0].Tool == "bash" { // as the extension, before the step ends
						placeholder, _ := json.Marshal(map[string]any{
							"id": stepID(), "input": steps[0].Input, "output": out, "failed": failed, "file": steps[0].File,
						})
						request, _ := json.Marshal(map[string]any{
							"type": "extension_ui_request", "id": "r" + strconv.Itoa(asks), "method": "input",
							"title": "nxy:recorte", "placeholder": string(placeholder),
						})
						say(string(request))
						trimming = true
						continue
					}
				}
				end, _ := json.Marshal(map[string]any{
					"type": "tool_execution_end", "toolCallId": stepID(), "toolName": steps[0].Tool,
					"result": map[string]any{"content": out}, "isError": failed,
				})
				say(string(end))
				if steps = steps[1:]; len(steps) > 0 {
					nextStep()
				} else {
					say(settled)
				}
				continue
			}
			if memoryCall != "" { // without a value it was cancelled
				var v struct {
					Text   string `json:"text"`
					Failed bool   `json:"failed"`
				}
				v.Failed = c.Value == nil
				if c.Value != nil {
					_ = json.Unmarshal([]byte(*c.Value), &v)
				}
				end, _ := json.Marshal(map[string]any{
					"type": "tool_execution_end", "toolCallId": memoryCall, "toolName": memoryName,
					"result": map[string]any{"content": v.Text}, "isError": v.Failed,
				})
				say(string(end))
				memoryCall = ""
			}
			if runningCall != "" && c.Value != nil {
				var v struct {
					Allow  bool   `json:"allow"`
					Reason string `json:"reason"`
				}
				_ = json.Unmarshal([]byte(*c.Value), &v)
				end, _ := json.Marshal(map[string]any{
					"type": "tool_execution_end", "toolCallId": runningCall,
					"result": map[string]any{"content": v.Reason}, "isError": !v.Allow,
				})
				say(string(end))
				runningCall = ""
			}
			if len(next) > 0 {
				startStep(next[0])
				next = next[1:]
			}
			if unanswered > 0 {
				if unanswered--; unanswered == 0 {
					say(settled)
				}
			}
			continue
		}
		if running { // a message during a turn is queued and then delivered
			quoted, _ := json.Marshal(c.Message)
			disposition(c.ID, "queued")
			steering, followUp := string(quoted), ""
			if c.StreamingMode == "followUp" || c.Type == "follow_up" {
				steering, followUp = followUp, steering
			}
			say(`{"type":"queue_update","steering":[`+steering+`],"followUp":[`+followUp+`]}`,
				`{"type":"queue_update","steering":[],"followUp":[]}`,
				userMessage(c.Message, c.Images...), message, delta("visto"), settled)
			running = false
			continue
		}
		switch c.Message {
		case "sin dato":
			usage = map[string]any{"tokens": nil, "contextWindow": 200000, "percent": nil}
		case "sin ventana":
			usage = nil
		}
		switch text := c.Message; {
		case strings.HasPrefix(text, "registros "): // a turn with those records
			var records []string
			_ = json.Unmarshal([]byte(strings.TrimPrefix(text, "registros ")), &records)
			disposition(c.ID, "started")
			say(start)
			say(records...)
			say(settled)
		case strings.HasPrefix(text, "rechaza "): // records and then a no, the last one its error
			var records []string
			_ = json.Unmarshal([]byte(strings.TrimPrefix(text, "rechaza ")), &records)
			say(records[:len(records)-1]...)
			no, _ := json.Marshal(map[string]any{"type": "response", "id": c.ID, "success": false, "error": records[len(records)-1]})
			say(string(no))
		case strings.HasPrefix(text, "memoria "): // a tool of the memory, as the extension runs it
			asks++
			tool, input, _ := strings.Cut(strings.TrimPrefix(text, "memoria "), " ")
			memoryCall, memoryName = "llamada-"+strconv.Itoa(asks), tool
			begin, _ := json.Marshal(map[string]any{
				"type": "tool_execution_start", "toolCallId": memoryCall, "toolName": tool, "args": json.RawMessage(input),
			})
			placeholder, _ := json.Marshal(map[string]any{"id": memoryCall, "tool": tool, "input": json.RawMessage(input)})
			request, _ := json.Marshal(map[string]any{
				"type": "extension_ui_request", "id": "p" + strconv.Itoa(asks), "method": "input",
				"title": "nxy:memoria", "placeholder": string(placeholder),
			})
			disposition(c.ID, "started")
			say(start, string(begin), string(request))
			unanswered, stopping = 1, "obediente"
		case strings.HasPrefix(text, "pasos "): // several steps of one turn
			_ = json.Unmarshal([]byte(strings.TrimPrefix(text, "pasos ")), &steps)
			disposition(c.ID, "started")
			say(start)
			nextStep()
			stopping = "obediente"
		// calls of one turn that do not end: asked all at once, or each one after
		// the verdict of the one before
		case strings.HasPrefix(text, "juntas "), strings.HasPrefix(text, "seguidas "):
			verb, list, _ := strings.Cut(text, " ")
			var all []fakeStep
			_ = json.Unmarshal([]byte(list), &all)
			disposition(c.ID, "started")
			say(start)
			unanswered, stopping = len(all), "obediente"
			if verb == "seguidas" {
				next, all = all[1:], all[:1]
			}
			for _, step := range all {
				startStep(step)
			}
		case strings.HasPrefix(text, "salida "): // the output of a grep to be checked
			asks++
			placeholder, _ := json.Marshal(map[string]any{
				"id": "llamada-" + strconv.Itoa(asks), "tool": "grep", "input": map[string]any{},
				"output": strings.TrimPrefix(text, "salida "),
			})
			request, _ := json.Marshal(map[string]any{
				"type": "extension_ui_request", "id": "p" + strconv.Itoa(asks), "method": "input",
				"title": "nxy:grep", "placeholder": string(placeholder),
			})
			disposition(c.ID, "started")
			say(start, string(request))
			unanswered, stopping = 1, "obediente"
		case strings.HasPrefix(text, "permiso "), strings.HasPrefix(text, "corre "), strings.HasPrefix(text, "buscador "), strings.HasPrefix(text, "web "):
			asks++
			verb, rest, _ := strings.Cut(text, " ")
			var role string // what the extension tells of a tool of the web
			if verb == "web" {
				role, rest, _ = strings.Cut(rest, " ")
			}
			var search json.RawMessage // what the extension tells of a searcher
			if verb == "buscador" {
				found, after, _ := strings.Cut(rest, " ")
				search, rest = json.RawMessage(found), after
			}
			tool, input, _ := strings.Cut(rest, " ")
			// a fixed searcher also ends its call, to see the step
			if verb == "corre" || strings.Contains(string(search), `"fixed":true`) {
				runningCall = "llamada-" + strconv.Itoa(asks)
			}
			placeholder, _ := json.Marshal(map[string]any{
				"id": "llamada-" + strconv.Itoa(asks), "tool": tool, "input": json.RawMessage(input), "search": search, "web": role,
			})
			request, _ := json.Marshal(map[string]any{
				"type": "extension_ui_request", "id": "p" + strconv.Itoa(asks), "method": "input",
				"title": "nxy:permiso", "placeholder": string(placeholder),
			})
			disposition(c.ID, "started")
			say(start)
			if runningCall != "" {
				begin, _ := json.Marshal(map[string]any{
					"type": "tool_execution_start", "toolCallId": runningCall,
					"toolName": tool, "args": json.RawMessage(input),
				})
				say(string(begin))
			}
			say(string(request))
			unanswered, stopping = 1, "obediente"
		case text == "cuatro":
			disposition(c.ID, "started")
			say(start,
				`{"type":"extension_ui_request","id":"s1","method":"select","title":"¿Cuál?","options":["a","b"],"timeout":60000}`,
				`{"type":"extension_ui_request","id":"c1","method":"confirm","title":"¿Seguro?","message":"se borra"}`,
				`{"type":"extension_ui_request","id":"i1","method":"input","title":"Nombre","placeholder":"uno"}`,
				`{"type":"extension_ui_request","id":"e1","method":"editor","title":"Texto","prefill":"antes\ndespués"}`)
			unanswered = 4
		case text == "vence":
			disposition(c.ID, "started")
			say(start, `{"type":"extension_ui_request","id":"t1","method":"input","title":"Ya","timeout":200}`)
			stopping = "obediente"
		case text == "no termina": // a tool that runs until it is stopped
			disposition(c.ID, "started")
			say(start, `{"type":"tool_execution_start","toolCallId":"h1","toolName":"bash","args":{"command":"sleep"}}`)
			stopping = "con herramienta"
		case text == "espera respuesta":
			disposition(c.ID, "started")
			say(start, `{"type":"extension_ui_request","id":"w1","method":"confirm","title":"¿Seguimos?"}`)
			stopping = "obediente"
		case text == "/preguntar": // asks without a turn
			say(`{"type":"extension_ui_request","id":"f1","method":"select","title":"¿Cuál?","options":["a"]}`)
			disposition(c.ID, "handled")
		case text == "avisos":
			disposition(c.ID, "started")
			say(start,
				`{"type":"extension_ui_request","id":"n1","method":"notify","message":"falló","notifyType":"error"}`,
				`{"type":"extension_ui_request","id":"n2","method":"setStatus","statusKey":"k","statusText":"no se ve"}`,
				`{"type":"extension_ui_request","id":"n3","method":"notify","message":"listo"}`,
				settled)
		case text == "/nxy-providers", strings.HasPrefix(text, "/nxy-providers "):
			// as the extension: with an id that provider is read again, and its
			// models are there from then on
			_, id, _ := strings.Cut(text, " ")
			if id == "nuevo" {
				added := fakeModels[0]
				added.Provider, added.ID, added.Name = "nuevo", "uno", "Uno"
				models = append(models, added)
			}
			if os.Getenv(fakeModeVar) != "sin proveedores" {
				all := []map[string]any{
					{"id": "anthropic", "name": "Anthropic", "ready": true, "account": true, "key": true},
					{"id": "nuevo", "name": "Nuevo", "ready": id == "nuevo", "account": false, "key": true},
					{"id": "claude-bridge", "name": "claude-bridge", "ready": true, "account": false, "key": true},
					{"id": "ambiente", "name": "Ambiente", "ready": true, "account": false, "key": false},
				}
				if os.Getenv(fakeModeVar) == "sin puente" {
					all = slices.DeleteFunc(all, func(p map[string]any) bool { return p["id"] == "claude-bridge" })
				}
				list, _ := json.Marshal(all)
				status, _ := json.Marshal(map[string]any{
					"type": "extension_ui_request", "id": "pv", "method": "setStatus",
					"statusKey": "nxy:providers", "statusText": string(list),
				})
				if os.Getenv(fakeModeVar) == "proveedores mudo" && !muted {
					muted = true
					continue // the first one gets no answer
				}
				say(string(status))
			}
			// as Pi runs a command that waits: the next one is taken meanwhile
			if os.Getenv(fakeModeVar) == "proveedores juntos" {
				id := c.ID
				time.AfterFunc(300*time.Millisecond, func() { disposition(id, "handled") })
				continue
			}
			disposition(c.ID, "handled")
		case strings.HasPrefix(text, "/expande "): // as a template of Pi
			disposition(c.ID, "started")
			say(start, userMessage("texto de "+strings.TrimPrefix(text, "/expande ")), settled)
		case strings.HasPrefix(text, "/skill:"): // as Pi expands a skill
			name, args, _ := strings.Cut(strings.TrimPrefix(text, "/skill:"), " ")
			disposition(c.ID, "started")
			say(start, userMessage("<skill name=\""+name+"\" location=\"l\">\ncuerpo\n</skill>\n\n"+args), settled)
		case strings.HasPrefix(text, "/"):
			disposition(c.ID, "handled")
		case text == "sin cuenta":
			say(`{"type":"response","id":"` + c.ID + `","success":false,"error":"401 authentication_error"}`)
		case text == "rechazado":
			say(`{"type":"response","id":"` + c.ID + `","success":false,"error":"no hay modelo"}`)
		case text == "herramienta":
			disposition(c.ID, "started")
			say(start, userMessage(text),
				`{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"ls"}}`,
				`{"type":"tool_execution_update","toolCallId":"c1","partialResult":{"content":"a.go\n"}}`,
				`{"type":"tool_execution_end","toolCallId":"c1","result":{"content":"a.go\nb.go\n"},"isError":false}`,
				settled)
		case text == "largo":
			// agent_start comes before the response: either opens the turn
			say(start, userMessage(text), message, delta("trabajando"))
			disposition(c.ID, "started")
			running = true
		case text == "cola": // keeps a queue and delivers when told
			disposition(c.ID, "started")
			say(start, userMessage(text), message, delta("trabajando"))
			queue = &fakeQueue{running: true}
		case text == "compactando":
			disposition(c.ID, "started")
			say(start, userMessage(text), `{"type":"compaction_start","reason":"threshold"}`)
			running = true
		case text == "compacta antes": // answers long after the compaction began
			say(`{"type":"compaction_start","reason":"threshold"}`)
			time.Sleep(2500 * time.Millisecond)
			say(`{"type":"compaction_end","reason":"threshold"}`)
			disposition(c.ID, "started")
			say(start, userMessage(text), settled)
		case text == "caete":
			disposition(c.ID, "started")
			say(start, userMessage(text), message, delta("a medias"))
			fmt.Fprintln(os.Stderr, "se rompió todo")
			os.Exit(2)
		case text == "morite": // dies before answering
			fmt.Fprintln(os.Stderr, "sin credenciales")
			os.Exit(3)
		case text == "muchos":
			disposition(c.ID, "started")
			say(start, message)
			for range 5000 {
				say(delta("x"))
			}
			say(settled)
			fakeLog(fakeEntry{Type: "wrote_all"})
		case text == "mudo":
		case text == "tardío": // starts once it was told to abort
			stopping, prompt = text, c.ID
		case text == "obediente", text == "sin asentarse", text == "se va", text == "colgado":
			disposition(c.ID, "started")
			say(start, userMessage(text))
			if text == "colgado" {
				grandchild()
			}
			say(`{"type":"queue_update","steering":["pendiente"],"followUp":[]}`)
			if text == "colgado" { // reads nothing any more
				_, _ = io.ReadFull(blocked{}, make([]byte, 1))
			}
			stopping = text
		case text == "pregunta": // asks and answers the prompt much later
			say(`{"type":"extension_ui_request","id":"q1","method":"confirm","title":"¿Seguimos?"}`)
			pause()
			disposition(c.ID, "handled")
		case text == "sordo": // stops reading its stdin
			disposition(c.ID, "handled")
			_, _ = io.ReadFull(blocked{}, make([]byte, 1))
		default:
			disposition(c.ID, "started")
			say(start, userMessage(text, c.Images...), message, delta("ho"), delta("la"),
				`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"hola"}],"stopReason":"stop"}}`,
				settled)
		}
	}
}

// fakeQueue is the queue of the fake that keeps one as Pi does. A
// set_thinking_level with a level "cola ..." tells it what to do.
type fakeQueue struct {
	steering, followUp []fakeEntry
	running            bool
	dies               bool   // on the next clear_queue
	late               string // id of the message answered only on an abort
}

func (q *fakeQueue) update() {
	texts := func(list []fakeEntry) []string {
		out := []string{}
		for _, e := range list {
			out = append(out, e.Message)
		}
		return out
	}
	b, _ := json.Marshal(map[string]any{"type": "queue_update", "steering": texts(q.steering), "followUp": texts(q.followUp)})
	say(string(b))
}

// take says if the command was of the queue.
func (q *fakeQueue) take(c fakeEntry) bool {
	const tool = `{"type":"tool_execution_start","toolCallId":"q1","toolName":"bash","args":{"command":"ls"}}`
	switch c.Type {
	case "prompt", "steer", "follow_up":
		if of, ok := strings.CutPrefix(c.Message, "/expande "); ok {
			c.Message = "texto de " + of // as Pi holds it once expanded
		}
		if c.Type == "prompt" && !q.running {
			q.running = true
			disposition(c.ID, "started")
			say(start, userMessage(c.Message, c.Images...))
			return true
		}
		if c.Type == "follow_up" || c.StreamingMode == "followUp" {
			q.followUp = append(q.followUp, c)
		} else {
			q.steering = append(q.steering, c)
		}
		q.update()
		if strings.HasPrefix(c.Message, "lento ") && q.late == "" && len(q.steering)+len(q.followUp) == 1 {
			q.late = c.ID
			return true
		}
		disposition(c.ID, "queued")
	case "clear_queue":
		if q.dies {
			os.Exit(2)
		}
		texts := map[string][]string{"steering": {}, "followUp": {}}
		for _, e := range q.steering {
			texts["steering"] = append(texts["steering"], e.Message)
		}
		for _, e := range q.followUp {
			texts["followUp"] = append(texts["followUp"], e.Message)
		}
		q.steering, q.followUp = nil, nil
		q.update()
		respond(c.ID, texts)
	case "abort":
		if q.late != "" {
			disposition(q.late, "queued")
			q.late = ""
		}
		q.running = false
		say(`{"type":"agent_settled","aborted":true}`)
		respond(c.ID, nil)
	case "set_thinking_level":
		what, ok := strings.CutPrefix(c.Level, "cola ")
		if !ok {
			return false
		}
		switch what {
		case "entrega":
			list := &q.steering
			if len(*list) == 0 {
				list = &q.followUp
			}
			next := (*list)[0]
			*list = (*list)[1:]
			q.update()
			say(userMessage(next.Message, next.Images...))
		case "respuesta":
			say(message)
		case "fin respuesta":
			say(`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"toolUse"}}`)
		case "herramienta":
			say(tool)
		case "fin herramienta":
			say(`{"type":"tool_execution_end","toolCallId":"q1","result":{"content":""},"isError":false}`)
		case "fin":
			q.running = false
			say(settled)
		case "morir":
			q.dies = true
		}
		respond(c.ID, nil)
	default:
		return false
	}
	return true
}

// fakeStop answers the two commands of a stop as the scenario says, and returns
// the scenario that goes on.
func fakeStop(scenario, prompt string, c fakeEntry) string {
	const aborted = `{"type":"agent_settled","aborted":true}`
	queue := map[string][]string{"steering": {"pendiente"}, "followUp": {}}
	switch {
	case scenario == "se va": // leaves without answering
		if c.Type == "abort" {
			os.Exit(1)
		}
	case c.Type == "clear_queue":
		if scenario == "tardío" || scenario == "resumiendo" {
			queue["steering"] = []string{}
		}
		say(`{"type":"queue_update","steering":[],"followUp":[]}`)
		respond(c.ID, queue)
	case scenario == "con herramienta" && c.Type == "abort": // ends it failed
		say(`{"type":"tool_execution_end","toolCallId":"h1","result":{"content":"cortada"},"isError":true}`, aborted)
		respond(c.ID, nil)
		return ""
	case scenario == "resumiendo":
		say(`{"type":"compaction_end","reason":"manual","aborted":true}`,
			`{"type":"response","id":"`+prompt+`","success":false,"error":"Compaction cancelled"}`)
		respond(c.ID, nil)
		return ""
	case scenario == "obediente":
		say(aborted)
		respond(c.ID, nil)
		return ""
	case scenario == "tardío": // idle for this abort; the turn starts after it
		respond(c.ID, nil)
		disposition(prompt, "started")
		say(start)
		return "obediente"
	default:
		respond(c.ID, nil)
	}
	return scenario
}

// grandchild starts a process that holds the stdout of the fake.
func grandchild() {
	gc := exec.Command(os.Args[0])
	gc.Env = append(os.Environ(), fakeVar+"=sleep")
	gc.Stdout = os.Stdout
	ownGroup(gc)
	if err := gc.Start(); err != nil {
		panic(err)
	}
	fakeLog(fakeEntry{Type: "nieto", ID: strconv.Itoa(gc.Process.Pid)})
}
