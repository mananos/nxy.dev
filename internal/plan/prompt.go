package plan

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"text/template"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

//go:embed prompts/planner.md
var plannerTemplate string

var plannerTmpl = template.Must(template.New("planner").Parse(plannerTemplate))

//go:embed prompts/implementer.md
var implementerTemplate string

var implementerTmpl = template.Must(template.New("implementer").Parse(implementerTemplate))

//go:embed prompts/affectedfix.md
var affectedFixTemplate string

var affectedFixTmpl = template.Must(template.New("affectedfix").Parse(affectedFixTemplate))

type affectedFixData struct {
	Feature   domain.Feature
	Exe       string
	Decisions []domain.Decision
	Failure   string
	Mem       string
}

// AffectedFixPrompt builds the prompt of the implementer that fixes the
// failing affected tests of the feature. mem is the memory packet (empty prints no section).
func AffectedFixPrompt(f domain.Feature, exe, mem string) string {
	d := affectedFixData{Feature: f, Exe: strings.ReplaceAll(exe, `\`, "/"), Mem: mem}
	if f.Plan != nil {
		d.Decisions = f.Plan.Decisions
	}
	if f.Affected != nil {
		d.Failure = f.Affected.Failure
	}
	var b strings.Builder
	if err := affectedFixTmpl.Execute(&b, d); err != nil {
		return "nxy: could not build the affected fix prompt: " + err.Error()
	}
	return b.String()
}

// plannerExample is the example plan of the prompt; the tests check it is valid.
const plannerExample = `{
  "title": "Greet by name",
  "decisions": [{"scope": "task", "text": "Greeting stays English", "question": "Which language?"}],
  "criteria": [
    {"id": "R1", "text": "greet(name) returns \"Hello, <name>\"", "test": "tdd"},
    {"id": "R2", "text": "The README shows the new greeting", "test": "manual", "check": "README usage section"}
  ],
  "batches": [
    {
      "n": 1,
      "title": "Greeting function",
      "covers": ["R1", "R2"],
      "read": ["internal/greet/greet.go:1-40"],
      "change": [
        {"at": "internal/greet/greet.go:12", "what": "add greet(name) returning Hello, name"},
        {"at": "README.md:30", "what": "document the greeting"}
      ],
      "test": {"kind": "new", "name": "TestGreet", "accept": "go test ./internal/greet/"},
      "risk": "low"
    }
  ],
  "suite": "go test ./...",
  "d2": "cli -> greet: calls\ngreet -> README: documented in",
  "risks": ["Callers of the old signature"],
  "questions": [
    {
      "question": "Where should the greeting live?",
      "header": "Location",
      "options": [
        {"label": "internal/greet", "description": "New package", "recommended": true},
        {"label": "cmd/nxy", "description": "Next to main"}
      ]
    }
  ]
}`

// multiRepoExample is the example of a plan over two repos, with the session folder being "api"
// ("." is it, "../web" its sibling); the tests check it is valid.
const multiRepoExample = `{
  "title": "Greeting endpoint and page",
  "repos": [
    {"path": ".", "role": "contract", "suite": "go test ./..."},
    {"path": "../web", "role": "consumer", "suite": "npm test"}
  ],
  "decisions": [{"scope": "repo", "text": "Greeting is served as JSON", "question": "How does the API return the greeting?", "repo": "api"}],
  "criteria": [
    {"id": "R1", "text": "GET /greet returns the greeting", "test": "tdd"},
    {"id": "R2", "text": "The page shows the greeting", "test": "tdd"}
  ],
  "batches": [
    {
      "n": 1,
      "title": "Greeting endpoint",
      "covers": ["R1"],
      "change": [{"at": "api/internal/greet/handler.go (new)", "what": "serve GET /greet as JSON"}],
      "test": {"kind": "new", "name": "TestGreetHandler", "accept": "go test ./internal/greet/"},
      "risk": "low"
    },
    {
      "n": 2,
      "title": "Greeting page",
      "covers": ["R2"],
      "change": [{"at": "web/src/Greeting.tsx (new)", "what": "fetch /greet and show it"}],
      "test": {"kind": "new", "name": "Greeting.test.tsx", "accept": "npm test -- Greeting"},
      "risk": "low",
      "depends": [1]
    }
  ]
}`

//go:embed prompts/planner-engineer.md
var plannerEngineerTemplate string

var plannerEngineerTmpl = template.Must(template.New("planner-engineer").Parse(plannerEngineerTemplate))

// engineerExample is the example plan of the engineer prompt: no questions, no decisions of its own.
const engineerExample = `{
  "title": "Greet by name",
  "criteria": [
    {"id": "R1", "text": "greet(name) returns \"Hello, <name>\"", "test": "tdd"}
  ],
  "batches": [
    {
      "n": 1,
      "title": "Greeting function",
      "covers": ["R1"],
      "read": ["internal/greet/greet.go:1-40"],
      "change": [{"at": "internal/greet/greet.go:12", "what": "add greet(name) returning Hello, name"}],
      "test": {"kind": "new", "name": "TestGreet", "accept": "go test ./internal/greet/"},
      "risk": "low"
    }
  ],
  "suite": "go test ./...",
  "d2": "cli -> greet: calls",
  "risks": ["Callers of the old signature"]
}`

type plannerData struct {
	Feature      domain.Feature
	Exe          string
	Example      string
	MultiExample string
	PrevJSON     string
	NotesJoined  []string
	Design       *domain.Design
	Delegated    []domain.Fork
	Mem          string
	// Done are the batches already green or accepted (a plan that extends a finished one) and Note
	// the latest change note, apart from the older ones in NotesJoined.
	Done []domain.Batch
	Note string
	// Replan is set when batches already ran: the plan is extended, not written from scratch.
	Replan bool
	// Now are the queued requests to plan now, numbered in arrival order ("1. text"); empty means
	// Note is the single latest note.
	Now []string
	// Pending are the batches not done yet (when Replan), Failed those among them with a cause.
	Pending []domain.Batch
	Failed  []failedBatch
	// MaxN is the highest batch number of the plan: new batches go after it.
	MaxN int
	// Started are the files a quick change already changed before it went large.
	Started []string
}

type failedBatch struct {
	N       int
	Title   string
	Failure string
}

// Ran reports whether any step of the plan left pending: the batches started to run.
func Ran(f domain.Feature) bool {
	for _, s := range f.State.Steps {
		if s.Status != domain.StepPending {
			return true
		}
	}
	return false
}

// PendingBatches are the batches of the plan that are not green or accepted, in plan order. Empty
// when nothing ran yet (then the whole plan is just the previous plan).
func PendingBatches(f domain.Feature) []domain.Batch {
	if f.Plan == nil || !Ran(f) {
		return nil
	}
	var out []domain.Batch
	for _, b := range f.Plan.Batches {
		done := false
		for _, s := range f.State.Steps {
			if s.N == b.N && (s.Status == domain.StepGreen || s.Status == domain.StepAccepted) {
				done = true
				break
			}
		}
		if !done {
			out = append(out, b)
		}
	}
	return out
}

// MaxN is the highest batch number of the plan, 0 when it has none.
func MaxN(p *domain.Plan) int {
	m := 0
	if p == nil {
		return m
	}
	for _, b := range p.Batches {
		m = max(m, b.N)
	}
	return m
}

// DoneBatches are the batches of the plan whose step is green or accepted, in plan order.
func DoneBatches(f domain.Feature) []domain.Batch {
	if f.Plan == nil {
		return nil
	}
	var out []domain.Batch
	for _, b := range f.Plan.Batches {
		for _, s := range f.State.Steps {
			if s.N == b.N && (s.Status == domain.StepGreen || s.Status == domain.StepAccepted) {
				out = append(out, b)
				break
			}
		}
	}
	return out
}

// PlannerPrompt builds the full prompt of the planner: the literal request,
// what the user answered, the previous plan if any, and how to save. An engineer feature gets
// the design instead of the conversation. mem is the memory packet (empty prints no section).
func PlannerPrompt(f domain.Feature, exe, mem string) string {
	engineer := f.Mode == domain.ModeEngineer
	d := plannerData{
		Feature:      f,
		Mem:          mem,
		Exe:          strings.ReplaceAll(exe, `\`, "/"),
		Example:      plannerExample,
		MultiExample: multiRepoExample,
		NotesJoined:  f.ChangeNotes,
		Started:      f.Started,
	}
	if len(f.ChangeNotes) > 0 && Ran(f) {
		d.Replan = true
		d.Done = DoneBatches(f)
		d.Pending = PendingBatches(f)
		d.MaxN = MaxN(f.Plan)
		for _, b := range d.Pending {
			if fl := f.ProofOf(b.N).Failure; strings.TrimSpace(fl) != "" {
				d.Failed = append(d.Failed, failedBatch{N: b.N, Title: b.Title, Failure: strings.TrimSpace(fl)})
			}
		}
		notes := f.ChangeNotes
		if n := f.ChangeNow; n > 0 && n <= len(notes) {
			for i, t := range notes[len(notes)-n:] {
				d.Now = append(d.Now, strconv.Itoa(i+1)+". "+t)
			}
			d.NotesJoined = notes[:len(notes)-n]
		} else {
			d.Note = notes[len(notes)-1]
			d.NotesJoined = notes[:len(notes)-1]
		}
	}
	tmpl := plannerTmpl
	if engineer {
		tmpl = plannerEngineerTmpl
		d.Example = engineerExample
		d.Design = f.Design
		if f.Design != nil {
			for _, fk := range f.Design.Agenda {
				if fk.Status == domain.ForkDelegated {
					d.Delegated = append(d.Delegated, fk)
				}
			}
		}
	}
	if f.Plan != nil {
		prev := *f.Plan
		prev.Replaced = nil
		if engineer {
			// nxy owns the design's decisions in the plan; the planner only sees (and revises) its own.
			prev.Decisions = nil
			for _, x := range f.Plan.Decisions {
				if x.By == domain.ByPlanner {
					x.ID, x.By, x.Dissent = "", "", ""
					prev.Decisions = append(prev.Decisions, x)
				}
				// criteria are the approved ones and there are no questions in engineer.
				prev.Questions = nil
				prev.Criteria = nil
				if f.Design != nil {
					prev.Criteria = f.Design.Criteria
				}
			}
		}
		if b, err := json.MarshalIndent(prev, "", "  "); err == nil {
			d.PrevJSON = string(b)
		}
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, d); err != nil {
		return "nxy: could not build the planner prompt: " + err.Error()
	}
	return b.String()
}

// sharedCriterion is a criterion plus the other batches that also cover it.
type sharedCriterion struct {
	domain.Criterion
	Others []int
}

// OthersText is "2, 3" for the template.
func (c sharedCriterion) OthersText() string {
	s := make([]string, len(c.Others))
	for i, n := range c.Others {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

type implementerData struct {
	Feature   domain.Feature
	Exe       string
	Batch     domain.Batch
	Total     int
	Decisions []domain.Decision
	Criteria  []sharedCriterion
	Shared    bool
	Accept    string
	RepoLine  string
	Need      Need
	Failure   string
	RedDone   bool
	Mem       string
}

// ImplementerPrompt builds the full prompt of the implementer for the batch
// the feature is on (f.Next.Batch). mem is the memory packet (empty prints no section).
func ImplementerPrompt(f domain.Feature, exe, mem string) string {
	return ImplementerPromptFor(f, f.Next.Batch, exe, mem)
}

// ImplementerPromptFor builds the implementer prompt of batch n.
func ImplementerPromptFor(f domain.Feature, n int, exe, mem string) string {
	if f.Plan == nil {
		return "nxy: could not build the implementer prompt: no batch to implement"
	}
	p := *f.Plan
	pb, found := p.Batch(n)
	if !found {
		return "nxy: could not build the implementer prompt: no batch to implement"
	}
	d := implementerData{
		Feature:   f,
		Mem:       mem,
		Exe:       strings.ReplaceAll(exe, `\`, "/"),
		Batch:     pb,
		Total:     len(p.Batches),
		Decisions: p.Decisions,
		Accept:    pb.Test.Accept,
		Need:      NeedOf(p, n),
	}
	if r, ok := f.RepoByName(d.Batch.Repo); ok && len(p.Repos) > 0 {
		dir := r.Checkout
		if dir == "" {
			dir = r.Root
		}
		d.RepoLine = "This batch works in repo " + r.Name + ", checkout `" + strings.ReplaceAll(dir, `\`, "/") + "`: `" + r.Name + "/x` is `<checkout>/x`."
	}
	for _, id := range d.Batch.Covers {
		for _, r := range p.Criteria {
			if r.ID == id {
				sc := sharedCriterion{Criterion: r}
				for i, ob := range p.Batches {
					if i+1 == n {
						continue
					}
					for _, oid := range ob.Covers {
						if oid == id {
							sc.Others = append(sc.Others, i+1)
							break
						}
					}
				}
				if len(sc.Others) > 0 {
					d.Shared = true
				}
				d.Criteria = append(d.Criteria, sc)
			}
		}
	}
	if pr := f.ProofOf(n); pr.Failure != "" || pr.Red != nil {
		d.Failure = pr.Failure
		d.RedDone = pr.Red != nil && pr.Red.Exit != 0
	}
	var b strings.Builder
	if err := implementerTmpl.Execute(&b, d); err != nil {
		return "nxy: could not build the implementer prompt: " + err.Error()
	}
	return b.String()
}
