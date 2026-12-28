package pi

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// workTools are the tools of the work: every chat has them, with or without
// memory.
//
//go:embed extension/work.json
var workTools []byte

const (
	askTool   = "nxy_ask"
	tasksTool = "nxy_tasks"
)

// The most a list of tasks takes, and the text of one of them.
const (
	maxTasks    = 20
	maxTaskText = 100
)

func workTool(name string) bool { return name == askTool || name == tasksTool }

// askRequest is what the extension puts in the placeholder of its input for
// nxy_ask.
type askRequest struct {
	Input struct {
		Question string `json:"question"`
		Options  []struct {
			Label string `json:"label"`
			About string `json:"about"`
		} `json:"options"`
	} `json:"input"`
}

// tasksRequest is what the extension puts in the placeholder of its input for
// nxy_tasks.
type tasksRequest struct {
	Tool  string `json:"tool"`
	Input struct {
		Tasks []chat.Task `json:"tasks"`
	} `json:"input"`
}

// list keeps the list of tasks of nxy_tasks and tells the model how it is left.
// One that is not valid changes nothing.
func (s *Session) list(id string, tasks []chat.Task) {
	w := s.opts.Words
	valid := len(tasks) > 0 && len(tasks) <= maxTasks
	done, current := 0, ""
	for i := range tasks {
		t := &tasks[i]
		t.Text = strings.Join(strings.Fields(t.Text), " ")
		valid = valid && t.Text != "" && utf8.RuneCountInString(t.Text) <= maxTaskText
		switch t.State {
		case chat.TaskDone:
			done++
		case chat.TaskActive:
			valid = valid && current == ""
			current = t.Text
		case chat.TaskPending:
		default:
			valid = false
		}
	}
	if !valid {
		s.tell(id, memoryReply{Text: w.Say("pi.tasks.invalid", "tasks", maxTasks, "letters", maxTaskText), Failed: true})
		return
	}
	s.emit(chat.Event{Type: chat.Tasks, Tasks: tasks})
	said := w.Say("pi.tasks.saved", "done", done, "total", len(tasks))
	if current != "" {
		said += ". " + w.Say("pi.tasks.current", "task", current)
	}
	s.tell(id, memoryReply{Text: said})
}

// work runs a tool of the work. nxy_ask waits for the person.
func (s *Session) work(r uiRequest) {
	if s.stopping != nil {
		s.respond(uiResponse{Type: "extension_ui_response", ID: r.ID, Cancelled: true})
		return
	}
	var t tasksRequest
	bad := json.Unmarshal([]byte(r.Placeholder), &t)
	if t.Tool == tasksTool {
		if bad != nil {
			t.Input.Tasks = nil // of another shape
		}
		s.list(r.ID, t.Input.Tasks)
		return
	}
	var p askRequest
	err := json.Unmarshal([]byte(r.Placeholder), &p)
	ask := chat.Ask{Kind: chat.AskSelect, Title: strings.TrimSpace(p.Input.Question), Own: true}
	valid := err == nil && ask.Title != "" && len(p.Input.Options) >= 2 && len(p.Input.Options) <= 4
	for _, o := range p.Input.Options {
		label := strings.TrimSpace(o.Label)
		// the answer is the label: two alike could not be told apart
		valid = valid && label != "" && !slices.Contains(ask.Options, label)
		ask.Options = append(ask.Options, label)
		ask.About = append(ask.About, strings.TrimSpace(o.About))
	}
	if !valid {
		s.tell(r.ID, memoryReply{Text: s.opts.Words.Say("pi.ask.invalid"), Failed: true})
		return
	}
	s.open(&question{id: r.ID, kind: chat.AskSelect, options: ask.Options, about: ask.Title}, ask)
}

// picked closes a question of nxy_ask: the model gets the option chosen or what
// was written.
func (s *Session) picked(q *question, a chat.Answer) {
	w := s.opts.Words
	reply := memoryReply{Text: w.Say("pi.ask.none"), Failed: true}
	if a.Cancelled || strings.TrimSpace(a.Value) == "" {
		a = chat.Answer{Cancelled: true}
	} else {
		a = chat.Answer{Value: a.Value}
		reply = memoryReply{Text: w.Say("pi.ask.said", "answer", a.Value)}
		if slices.Contains(q.options, a.Value) {
			reply.Text = w.Say("pi.ask.chose", "answer", a.Value)
		}
	}
	s.tell(q.id, reply)
	s.close(q, a)
}
