package pi

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/memory"
)

// memoryTools are the tools of the memory the extension registers.
//
//go:embed extension/tools.json
var memoryTools []byte

const (
	memoryTitle = "nxy:memoria" // of the input that runs a tool of nxy
	// toolsVar is how the extension is given the tools of nxy.
	toolsVar = "NXY_TOOLS"

	learnTool  = "nxy_learn"
	ruleTool   = "nxy_rule"
	recallTool = "nxy_recall"
)

// Memory is what the tools of the memory work on. Its methods may be called
// from any goroutine.
type Memory interface {
	Learn(ctx context.Context, text string, files []string) (memory.Learning, error)
	// Draft is a rule as Rule would save it, or why it would not.
	Draft(text, question string) (string, string, error)
	// Rule saves a rule the person already said yes to.
	Rule(ctx context.Context, text, question string) (memory.Rule, error)
	Recall(ctx context.Context, query string) ([]memory.Hit, error)
}

// memoryRequest is what the extension puts in the placeholder of its input.
type memoryRequest struct {
	Tool  string `json:"tool"`
	Input struct {
		Text     string   `json:"text"`
		Question string   `json:"question"`
		Query    string   `json:"query"`
		Files    []string `json:"files"`
	} `json:"input"`
}

// memoryReply is what the model gets of a tool of the memory.
type memoryReply struct {
	Text   string `json:"text"`
	Failed bool   `json:"failed,omitempty"`
}

// remembered is an operation of the memory that ended, for the loop to tell the
// process that asked.
type remembered struct {
	from  *process
	id    string
	reply memoryReply
	// call and places are of a search of places: what its step shows
	call   string
	places []chat.Place
}

// draft is a rule that waits for the yes of the person.
type draft struct{ text, question string }

func memoryTool(name string) bool {
	return name == learnTool || name == ruleTool || name == recallTool
}

// toolsValue is the value of toolsVar: the tools of the work, those that save
// tokens and, with memory,
// its own too.
func (s *Session) toolsValue() string {
	files := [][]byte{workTools}
	if !s.opts.noSavers {
		files = append(files, saveTools)
	}
	if s.opts.Memory != nil {
		files = append(files, memoryTools)
	}
	var tools []json.RawMessage
	for _, f := range files {
		var some []json.RawMessage
		_ = json.Unmarshal(f, &some) // TestAskTool reads them
		tools = append(tools, some...)
	}
	b, _ := json.Marshal(tools) // just read as JSON: it cannot fail
	return string(b)
}

// memorize runs a tool of the memory. The database is used aside, and a rule is
// only proposed: it is saved once the person says yes.
func (s *Session) memorize(r uiRequest) {
	var p memoryRequest
	m := s.opts.Memory
	if m == nil || s.stopping != nil || json.Unmarshal([]byte(r.Placeholder), &p) != nil || !memoryTool(p.Tool) {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	in, w := p.Input, s.opts.Words
	switch p.Tool {
	case learnTool:
		s.aside(r.ID, func(ctx context.Context) memoryReply {
			l, err := m.Learn(ctx, in.Text, in.Files)
			if err != nil {
				return memoryReply{Text: w.Say("pi.memory.unsaved", "why", w.Error(err)), Failed: true}
			}
			return memoryReply{Text: w.Say("pi.memory.saved", "name", l.Short)}
		})
	case recallTool:
		s.aside(r.ID, func(ctx context.Context) memoryReply {
			hits, err := m.Recall(ctx, in.Query)
			if err != nil {
				return memoryReply{Text: w.Say("pi.memory.unsearched", "why", w.Error(err)), Failed: true}
			}
			rows := make([]string, len(hits))
			for i, h := range hits {
				rows[i] = strings.TrimPrefix(h.Short+": ", ": ") + strings.Join(strings.Fields(h.Text), " ")
			}
			if len(rows) == 0 {
				return memoryReply{Text: w.Say("pi.memory.nothing")}
			}
			return memoryReply{Text: strings.Join(rows, "\n")}
		})
	case ruleTool:
		text, settles, err := m.Draft(in.Text, in.Question)
		if err != nil {
			s.tell(r.ID, memoryReply{Text: w.Say("pi.memory.unsaved", "why", w.Error(err)), Failed: true})
			return
		}
		s.open(&question{id: r.ID, kind: chat.AskConfirm, rule: &draft{text, settles}}, chat.Ask{
			Kind: chat.AskConfirm, Title: w.Say("pi.memory.ask"),
			Message: text + "\n\n" + w.Say("pi.memory.settles", "question", settles),
		})
	}
}

// ruled closes the question of a rule: only a yes saves it.
func (s *Session) ruled(q *question, a chat.Answer) {
	yes := !a.Cancelled && a.Confirmed != nil && *a.Confirmed
	if a.Cancelled {
		a = chat.Answer{Cancelled: true}
	} else {
		a = chat.Answer{Confirmed: &yes}
	}
	m, w, rule := s.opts.Memory, s.opts.Words, *q.rule
	if yes {
		s.aside(q.id, func(ctx context.Context) memoryReply {
			saved, err := m.Rule(ctx, rule.text, rule.question)
			if err != nil {
				return memoryReply{Text: w.Say("pi.memory.unsaved", "why", w.Error(err)), Failed: true}
			}
			return memoryReply{Text: w.Say("pi.memory.saved", "name", saved.Short)}
		})
	} else {
		s.tell(q.id, memoryReply{Text: w.Say("pi.memory.refused"), Failed: true})
	}
	s.close(q, a)
}

// aside runs an operation of the memory out of the loop, which may wait for the
// database. Close waits for it.
func (s *Session) aside(id string, do func(context.Context) memoryReply) {
	from := s.proc
	s.remembering.Add(1)
	go func() {
		defer s.remembering.Done()
		ctx, cancel := context.WithTimeout(context.Background(), replyTimeout)
		defer cancel()
		done := remembered{from: from, id: id, reply: do(ctx)}
		select {
		case s.memorized <- done:
		case <-s.done:
		}
	}()
}

// tell sends the extension what a tool of the memory gave.
func (s *Session) tell(id string, reply memoryReply) {
	b, _ := json.Marshal(reply) // a string and a boolean: it cannot fail
	value := string(b)
	s.respond(uiResponse{Type: "extension_ui_response", ID: id, Value: &value})
}
