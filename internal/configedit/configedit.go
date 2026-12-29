// Package configedit is the schema of the keys `nxy config` can change, and the pure helpers to
// validate a value, write it into a JSON object and tell where it comes from. It ports
// core/configedit.mjs for the keys the v2 reads: modules.filter, filter.engine and the model and
// effort of each role. The 1.x keys the v2 does not read (gate, flow, ui, tester, librarian) are
// not in the schema, and filter.engine and the v2 roles reviewer-quick and refuter are new.
package configedit

import (
	"fmt"
	"strings"
)

// Models and Efforts are the values a role can take.
var (
	Models  = []string{"haiku", "sonnet", "opus", "fable"}
	Efforts = []string{"low", "medium", "high", "xhigh", "max"}
	// Roles are the subagents whose model and effort the user can choose.
	Roles = []string{"planner", "implementer", "reviewer", "reviewer-quick", "refuter", "scout", "documenter"}
	// Engines are the values of review.engine: the reviewer as an agent (default) or isolated with claude -p.
	Engines = []string{"agent", "claude-p"}
	// Tones are the sounds nxy shell can give each kind of notice.
	Tones = []string{"soft", "low", "double"}
	// Searchers are the values of shell.searcher: automatic, or one searcher of the web.
	Searchers = []string{
		"auto", "anysearch", "baizhi", "bocha", "brave", "ceramic", "cloudflare",
		"deepseek", "degoog", "duckduckgo", "exa", "firecrawl", "gemini", "jina",
		"kagi", "keenable", "kimi", "linkup", "mistral", "ninerouter", "ollama",
		"openai", "parallel", "parallel-mcp", "perplexity", "querit", "searchinfinity", "searxng",
		"tabstack", "tavily", "tinyfish", "valyu", "xai", "you", "zai",
	}
)

// Field is one editable key. Options are the valid values (strings or bools); null is always valid
// and means "back to the default" (the key is removed).
type Field struct {
	ID      string
	Path    []string
	Options []any
	// UserOnly keys are of the person: the config of a repo does not count.
	UserOnly bool
	// RepoOnlyOff keys are taken from the config of a repo only to turn them off.
	RepoOnlyOff bool
}

var fields []Field

func init() {
	for _, r := range Roles {
		fields = append(fields,
			Field{ID: "roles." + r + ".model", Path: []string{"roles", r, "model"}, Options: toAny(Models)},
			Field{ID: "roles." + r + ".effort", Path: []string{"roles", r, "effort"}, Options: toAny(Efforts)})
	}
	fields = append(fields,
		Field{ID: "modules.filter", Path: []string{"modules", "filter"}, Options: []any{true, false}},
		Field{ID: "filter.engine", Path: []string{"filter", "engine"}, Options: []any{"auto", "rtk", "off"}},
		Field{ID: "batches.pause", Path: []string{"batches", "pause"}, Options: []any{true, false}},
		Field{ID: "branch.propose", Path: []string{"branch", "propose"}, Options: []any{true, false}},
		Field{ID: "review.engine", Path: []string{"review", "engine"}, Options: toAny(Engines)},
		Field{ID: "shell.lang", Path: []string{"shell", "lang"}, Options: []any{"es", "en"}},
		Field{ID: "shell.updates", Path: []string{"shell", "updates"}, Options: []any{true, false}},
		Field{ID: "shell.animation", Path: []string{"shell", "animation"}, Options: []any{true, false}},
		Field{ID: "shell.sound", Path: []string{"shell", "sound"}, Options: []any{true, false}},
		Field{ID: "shell.web", Path: []string{"shell", "web"}, Options: []any{true, false}, RepoOnlyOff: true},
		Field{ID: "shell.sound_done", Path: []string{"shell", "sound_done"}, Options: toAny(Tones)},
		Field{ID: "shell.sound_failed", Path: []string{"shell", "sound_failed"}, Options: toAny(Tones)},
		Field{ID: "shell.sound_waiting", Path: []string{"shell", "sound_waiting"}, Options: toAny(Tones)},
		// numbers are float64, as they arrive from the JSON
		Field{ID: "shell.sound_after", Path: []string{"shell", "sound_after"}, Options: []any{5.0, 10.0, 30.0, 60.0}},
		// percent of the chat in use; 0 turns the notice off
		Field{ID: "shell.context_notice", Path: []string{"shell", "context_notice"}, Options: []any{0.0, 70.0, 80.0, 90.0}},
		Field{ID: "shell.searcher", Path: []string{"shell", "searcher"}, Options: toAny(Searchers), UserOnly: true},
		Field{ID: "shell.trim", Path: []string{"shell", "trim"}, Options: []any{true, false}})
}

func toAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// Fields lists the editable keys in display order: the filter, then the roles.
func Fields() []Field {
	out := []Field{}
	for _, f := range fields {
		if f.ID == "modules.filter" || f.ID == "filter.engine" {
			out = append(out, f)
		}
	}
	for _, f := range fields {
		if f.ID != "modules.filter" && f.ID != "filter.engine" {
			out = append(out, f)
		}
	}
	return out
}

// Lookup finds a field by id.
func Lookup(id string) (Field, bool) {
	for _, f := range fields {
		if f.ID == id {
			return f, true
		}
	}
	return Field{}, false
}

// IsField reports whether id is an editable key.
func IsField(id string) bool {
	_, ok := Lookup(id)
	return ok
}

// Validate checks a value for a key; nil always passes (it removes the key).
func Validate(id string, value any) (ok bool, reason string) {
	f, known := Lookup(id)
	if !known {
		return false, "campo desconocido: " + id
	}
	if value == nil {
		return true, ""
	}
	for _, o := range f.Options {
		if o == value {
			return true, ""
		}
	}
	return false, fmt.Sprintf("valor inválido para %s: %v", id, value)
}

// SetPath is a copy of obj with value at path. A nil value removes the key and prunes the objects
// that end up empty (setPath of the 1.x).
func SetPath(obj map[string]any, path []string, value any) map[string]any {
	root := make(map[string]any, len(obj)+1)
	for k, v := range obj {
		root[k] = v
	}
	if len(path) == 0 {
		return root
	}
	head, rest := path[0], path[1:]
	if len(rest) == 0 {
		if value == nil {
			delete(root, head)
		} else {
			root[head] = value
		}
		return root
	}
	child, _ := root[head].(map[string]any)
	next := SetPath(child, rest, value)
	if value == nil && len(next) == 0 {
		delete(root, head)
	} else {
		root[head] = next
	}
	return root
}

// Files are the two config files, as decoded objects (nil when missing).
type Files struct {
	User, Repo map[string]any
}

// Source says where a key's value comes from.
type Source string

// The sources, as the 1.x names them.
const (
	SourceDefault Source = "default"
	SourceUser    Source = "user"
	SourceRepo    Source = "repo"
	SourceEnv     Source = "env"
)

// SourcesOf tells where the value of a key comes from: the environment (NXY_FILTER=0|1 for
// modules.filter, NXY_ENGINE=rtk|off for filter.engine) beats the repo file, which beats the user file.
// The repo file does not count for a UserOnly key, nor for a RepoOnlyOff one that is not false.
func SourcesOf(id string, files Files, getenv func(string) string) Source {
	f, ok := Lookup(id)
	if !ok {
		return SourceDefault
	}
	if getenv != nil {
		if id == "modules.filter" {
			if v := getenv("NXY_FILTER"); v == "0" || v == "1" {
				return SourceEnv
			}
		}
		if id == "filter.engine" {
			if v := getenv("NXY_ENGINE"); v == "rtk" || v == "off" {
				return SourceEnv
			}
		}
	}
	section, _ := files.Repo[f.Path[0]].(map[string]any)
	ignored := f.UserOnly || f.RepoOnlyOff && section[f.Path[len(f.Path)-1]] != false
	if !ignored && has(files.Repo, f.Path) {
		return SourceRepo
	}
	if has(files.User, f.Path) {
		return SourceUser
	}
	return SourceDefault
}

func has(obj map[string]any, path []string) bool {
	var cur any = obj
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		v, present := m[k]
		if !present {
			return false
		}
		cur = v
	}
	return true // a key saved as null counts as present, as in the 1.x
}

// RoleOf is the model and effort the config sets for a role (its name without the "nxy:" prefix).
// A missing, non-string or unknown value is "": the role keeps what its frontmatter says.
func RoleOf(cfg map[string]any, role string) (model, effort string) {
	roles, _ := cfg["roles"].(map[string]any)
	r, _ := roles[role].(map[string]any)
	m, _ := r["model"].(string)
	e, _ := r["effort"].(string)
	if !contains(Models, m) {
		m = ""
	}
	if !contains(Efforts, e) {
		e = ""
	}
	return m, e
}

// EngineOf is the review engine the config sets and the warning for an invalid value. A missing or
// null value is agent; an invalid one is agent too, with a warning that lists the valid values.
func EngineOf(cfg map[string]any) (engine, warning string) {
	review, _ := cfg["review"].(map[string]any)
	v, present := review["engine"]
	if !present || v == nil {
		return "agent", ""
	}
	if s, ok := v.(string); ok && contains(Engines, s) {
		return s, ""
	}
	return "agent", Problem{Key: "review.engine", Value: v}.Message()
}

// Problem is a roles.<role>.model or effort value, or a review.engine, the config carries that is not valid.
type Problem struct {
	Key   string
	Value any
}

// Message is the warning for the user, with the valid values.
func (p Problem) Message() string {
	if p.Key == "review.engine" {
		return fmt.Sprintf("review.engine: valor inválido %s; se usa agent (válidos: %s)", shown(p.Value), strings.Join(Engines, ", "))
	}
	valid := Models
	if strings.HasSuffix(p.Key, ".effort") {
		valid = Efforts
	}
	return fmt.Sprintf("%s: valor inválido %s; se ignora y queda lo que dice el agente (válidos: %s)", p.Key, shown(p.Value), strings.Join(valid, ", "))
}

// shown is the value of a config the repo carries as safe text: quoted (so control characters are
// escaped) and cut at 40 characters.
func shown(v any) string {
	s := fmt.Sprint(v)
	if rs := []rune(s); len(rs) > 40 {
		s = string(rs[:40]) + "…"
	}
	return fmt.Sprintf("%q", s)
}

// Invalid lists the role values of the config that are not a string of the valid list.
func Invalid(cfg map[string]any) []Problem {
	var out []Problem
	roles, _ := cfg["roles"].(map[string]any)
	for _, role := range Roles {
		r, _ := roles[role].(map[string]any)
		for _, k := range []struct {
			name  string
			valid []string
		}{{"model", Models}, {"effort", Efforts}} {
			v, present := r[k.name]
			if !present || v == nil {
				continue
			}
			if s, ok := v.(string); ok && contains(k.valid, s) {
				continue
			}
			out = append(out, Problem{Key: "roles." + role + "." + k.name, Value: v})
		}
	}
	if _, warn := EngineOf(cfg); warn != "" {
		review, _ := cfg["review"].(map[string]any)
		out = append(out, Problem{Key: "review.engine", Value: review["engine"]})
	}
	return out
}

// InvalidOf is the warning for the invalid values of one role, "" when there are none.
func InvalidOf(cfg map[string]any, role string) string {
	var msgs []string
	for _, p := range Invalid(cfg) {
		if strings.HasPrefix(p.Key, "roles."+role+".") {
			msgs = append(msgs, p.Message())
		}
	}
	return strings.Join(msgs, "; ")
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
