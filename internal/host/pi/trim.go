package pi

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/filter"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// saveTools are the tools that spend less of what is sent to the model: every
// chat has them, also with the trimming off, so that the cache of the provider
// holds.
//
//go:embed extension/save.json
var saveTools []byte

const (
	outputTool = "nxy_output"
	trimTitle  = "nxy:recorte" // of the input that sends the output of a command
)

const (
	maxWhole       = 4 << 20   // the most that is read of the file of an output
	maxTrimmed     = 100 << 10 // the most the model gets of a trimmed output
	maxGiven       = 50 << 10  // and of one answer of nxy_output
	maxKept        = 16 << 20  // all the kept outputs together
	maxKeptOutputs = 50
)

// statusRe is the line Pi adds under the output of a command that failed.
var statusRe = regexp.MustCompile(`(?:\n\n|^)(Command (?:exited with code -?\d+|aborted|timed out[^\n]*|terminated without an exit code))$`)

// trimRequest is what the extension puts in the placeholder of its input for the
// output of a command.
type trimRequest struct {
	ID     string          `json:"id"` // of the tool call
	Input  json.RawMessage `json:"input"`
	Output string          `json:"output"` // as the model would get it
	Failed bool            `json:"failed"`
	File   string          `json:"file"` // where Pi left the whole of one it cut
}

// cutOutput is an output the model did not get whole.
type cutOutput struct {
	name  string // what nxy_output knows it by
	whole string
	lines chat.Output
}

// trimDone is an output that was looked at aside; cut is nil if it stays as it
// is.
type trimDone struct {
	from          *process
	request, call string
	text          string // what the model gets
	cut           *cutOutput
}

// keptOutputs are the whole of the outputs that were trimmed, by their name. The
// oldest go once they are too many.
type keptOutputs struct {
	byName map[string]string
	names  []string // from the oldest
	size   int
}

func (k *keptOutputs) add(name, text string) {
	if k.byName == nil {
		k.byName = map[string]string{}
	}
	if old, ok := k.byName[name]; ok {
		k.size -= len(old)
		k.names = slices.DeleteFunc(k.names, func(n string) bool { return n == name })
	}
	k.byName[name], k.names, k.size = text, append(k.names, name), k.size+len(text)
	for len(k.names) > 1 && (len(k.names) > maxKeptOutputs || k.size > maxKept) {
		k.size -= len(k.byName[k.names[0]])
		delete(k.byName, k.names[0])
		k.names = k.names[1:]
	}
}

func (k *keptOutputs) get(name string) (string, bool) {
	text, ok := k.byName[name]
	return text, ok
}

// shorten looks at the output of a command out of the loop, which may have a
// long file to read. Close waits for it.
func (s *Session) shorten(r uiRequest) {
	var p trimRequest
	if s.stopping != nil || json.Unmarshal([]byte(r.Placeholder), &p) != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	from, w, on, condense := s.proc, s.opts.Words, s.opts.Trim, s.opts.Condense
	s.remembering.Add(1)
	go func() {
		defer s.remembering.Done()
		done := trimDone{from: from, request: r.ID, call: p.ID}
		if on == nil || on() {
			done.text, done.cut = trimOutput(p, w, condense)
		}
		select {
		case s.trimmed <- done:
		case <-s.done:
		}
	}()
}

// shortened gives the extension what the model reads of an output. Without a
// value the output stays as it is.
func (s *Session) shortened(done trimDone) {
	if done.cut == nil || s.stopping != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: done.request, Cancelled: true})
		return
	}
	if s.cuts == nil {
		s.cuts = map[string]*cutOutput{}
	}
	s.cuts[done.call] = done.cut
	s.outputs.add(done.cut.name, done.cut.whole)
	b, _ := json.Marshal(map[string]string{"text": done.text}) // a string: it cannot fail
	value := string(b)
	s.respond(uiResponse{Type: "extension_ui_response", ID: done.request, Value: &value})
}

// trimOutput is what the model reads of an output and what is kept of it. The
// cut is nil if the output stays as it is: it is not trimmed, the whole of it
// cannot be read or too much would still be left. The cut of condense, which may
// be nil, is used if it is a quarter shorter than that of nxy and keeps every
// error with its details.
func trimOutput(p trimRequest, w *words.Words, condense func(name, output string) (string, bool)) (string, *cutOutput) {
	command, ok := commandOf("bash", p.Input)
	if !ok {
		return "", nil
	}
	output, status := p.Output, ""
	if at := statusRe.FindStringSubmatchIndex(output); p.Failed && at != nil {
		output, status = output[:at[0]], "\n\n"+output[at[2]:at[3]]
	}
	if p.File != "" { // the exit code is not in the file
		if output, ok = wholeOf(p.File); !ok {
			return "", nil
		}
	}
	got := filter.TrimTo(command, output, p.Failed, maxTrimmed, func(missing int) string {
		return w.Say("pi.trim.gap", "lines", missing)
	})
	if name := filter.PipeFilter(command); condense != nil && name != "" && filter.Long(output) {
		if other, ok := condense(name, output); ok && len(other)*4 <= len(got.Text)*3 && filter.Keeps(output, other, p.Failed) {
			got.Text, got.Read = other, min(strings.Count(other, "\n")+1, got.Total)
		}
	}
	whole := got.Text == output
	if whole && (p.File == "" || !filter.MakesNoise(command) || len(output) > maxTrimmed) {
		return "", nil
	}
	var id [4]byte
	_, _ = rand.Read(id[:]) // it cannot fail
	name := hex.EncodeToString(id[:])
	text := got.Text + status
	if !whole { // whole is only what Pi had cut, which is given back
		text = got.Text + "\n" + w.Say("pi.trim.note", "read", got.Read, "total", got.Total, "id", name) + status
	}
	if len(text) > maxTrimmed+maxTrimmed/20 { // what goes around the lines
		return "", nil
	}
	return text, &cutOutput{name: name, whole: output + status, lines: chat.Output{ID: name, Total: got.Total, Read: got.Read, Shown: got.Shown}}
}

// wholeOf reads the file of an output, if it is one that is not too big.
func wholeOf(path string) (string, bool) {
	// looked at before it is opened: a pipe would block
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Size() > maxWhole {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxWhole+1))
	if err != nil || len(b) > maxWhole {
		return "", false
	}
	return strings.TrimRight(string(b), "\r\n"), true
}

// outputRequest is what the extension puts in the placeholder of its input for
// nxy_output.
type outputRequest struct {
	Input struct {
		ID   string `json:"id"`
		From int    `json:"from"`
		To   int    `json:"to"`
	} `json:"input"`
}

// output answers nxy_output with a kept output, or with the lines asked for.
func (s *Session) output(r uiRequest) {
	var p outputRequest
	if s.stopping != nil || json.Unmarshal([]byte(r.Placeholder), &p) != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	w := s.opts.Words
	whole, ok := s.outputs.get(p.Input.ID)
	if !ok {
		s.tell(r.ID, memoryReply{Text: w.Say("pi.trim.gone"), Failed: true})
		return
	}
	lines := strings.Split(whole, "\n")
	from, to := max(p.Input.From, 1), p.Input.To
	if to <= 0 || to > len(lines) {
		to = len(lines)
	}
	if from > to {
		s.tell(r.ID, memoryReply{Text: w.Say("pi.trim.range", "total", len(lines)), Failed: true})
		return
	}
	last, size := from, len(lines[from-1])
	for last < to && size+1+len(lines[last]) <= maxGiven {
		size += 1 + len(lines[last])
		last++
	}
	text := strings.Join(lines[from-1:last], "\n")
	cut := len(text) > maxGiven // a single line longer than an answer
	if cut {
		end := maxGiven
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
	}
	if cut || from > 1 || last < len(lines) {
		text = w.Say("pi.trim.part", "from", from, "to", last, "total", len(lines)) + "\n" + text
	}
	s.tell(r.ID, memoryReply{Text: text})
}
