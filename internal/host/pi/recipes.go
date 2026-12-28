package pi

import (
	"regexp"
	"slices"
	"strings"
)

// What a Makefile or a justfile runs for a target is read as it is written: the
// lines of its recipe and of those it depends on, with their variables put in.
// Whatever cannot be told makes the reading not sure, and the person decides.

const (
	variantsMax = 16 // how many ways a line may be read
	nestedMax   = 8  // how many variables inside variables

	// stand for what a function or a variable leaves: a shell variable, which is
	// not taken as a program nor as a place. filesLeft is for a list of files.
	functionLeft = "${FN}"
	filesLeft    = "${FILES}"
)

var (
	makeAssignment = regexp.MustCompile(`^(?:(?:export|override|private)[ \t]+)*([^\s:=#?+!]+)[ \t]*(::?=|:::=|\?=|\+=|!=|=)[ \t]*(.*)$`)
	posixShell     = regexp.MustCompile(`^((/usr)?/bin/)?(ba)?sh$|^/usr/bin/env (ba)?sh$`)
	shellFlag      = regexp.MustCompile(`^(-[euxco]+|pipefail)$`)
	// what make has without being told
	makeBuiltins = map[string]string{"MAKE": "make", "CURDIR": ".", "RM": "rm -f", "CC": "cc", "CXX": "g++", "AR": "ar"}
)

type makeRule struct {
	deps, lines []string
}

type makeReader struct {
	vars     map[string][]string // the values each one may have
	assigned map[string]string   // those given in the command
	rules    map[string]*makeRule
	order    []string // the targets as they appear
	commands []string
	unsure   bool
}

// makeRecipes are the commands make runs for goal, "" for the default one. sure
// is false if some of it cannot be told.
func makeRecipes(content, goal string, assigned []string) (commands []string, sure bool) {
	m := &makeReader{vars: map[string][]string{}, assigned: map[string]string{}, rules: map[string]*makeRule{}}
	for _, a := range assigned {
		name, value, _ := strings.Cut(a, "=")
		name = strings.TrimRight(name, ":?+")
		m.assigned[name] = value
		m.shellSetting(name, value)
	}
	m.unsure = m.unsure || strings.Contains(content, "$(eval") || strings.Contains(content, "${eval")
	oneShell := m.parse(content)
	// what is run while reading the file, also inside the variables
	for _, values := range m.vars {
		for _, v := range values {
			if strings.Contains(v, "$(shell") || strings.Contains(v, "${shell") {
				m.expand(v, nil, 0)
			}
		}
	}
	if goal == "" {
		goal = m.defaultGoal()
	}
	if goal != "" {
		m.run(goal, oneShell)
	}
	return m.commands, !m.unsure
}

// continues reports whether a line goes on in the next one.
func continues(line string) bool {
	return (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1
}

func (m *makeReader) parse(content string) (oneShell bool) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var current []string // the targets the recipe lines are of
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		recipe := current != nil && strings.HasPrefix(line, "\t")
		for continues(line) && i+1 < len(lines) {
			i++
			if recipe { // the shell drops the backslash and the end of the line
				line = line[:len(line)-1] + strings.TrimPrefix(lines[i], "\t")
			} else {
				line = line[:len(line)-1] + " " + strings.TrimLeft(lines[i], " \t")
			}
		}
		if recipe {
			for _, t := range current {
				m.rules[t].lines = append(m.rules[t].lines, line)
			}
			continue
		}
		if at := strings.IndexByte(line, '#'); at >= 0 && (at == 0 || line[at-1] != '\\') {
			line = line[:at]
		}
		t := strings.TrimSpace(line)
		fields := strings.Fields(t)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "ifeq", "ifneq", "ifdef", "ifndef", "else", "endif":
			continue // both ways are read
		case "define", "undefine", "load":
			m.unsure = true
			continue
		}
		if a := makeAssignment.FindStringSubmatch(t); a != nil {
			m.assign(a[1], a[2], a[3])
			current = nil
			continue
		}
		switch fields[0] {
		case "export", "unexport", "vpath", "override", "private", "include", "-include", "sinclude":
			m.unsure = m.unsure || len(fields) > 1 && fields[1] == "define"
			continue
		}
		colon := outside(t, ':')
		if colon < 0 {
			switch {
			case strings.HasPrefix(t, "$(info"), strings.HasPrefix(t, "$(warning"), strings.HasPrefix(t, "$(error"):
			case strings.HasPrefix(t, "$(shell"):
				m.expand(t, nil, 0)
			default:
				m.unsure = true
			}
			continue
		}
		left, right := strings.TrimSuffix(t[:colon], "&"), strings.TrimLeft(t[colon+1:], ":")
		inline := ""
		if at := outside(right, ';'); at >= 0 {
			right, inline = right[:at], right[at+1:]
		}
		current = nil
		if a := makeAssignment.FindStringSubmatch(strings.TrimSpace(right)); a != nil {
			m.assign(a[1], "=", a[3]) // of one target
			continue
		}
		if outside(right, ':') >= 0 {
			m.unsure = true
			continue
		}
		for _, v := range m.expand(left, nil, 0) {
			for _, target := range strings.Fields(v) {
				m.unsure = m.unsure || strings.Contains(target, "$")
				if target == ".ONESHELL" {
					oneShell = true
				}
				r := m.rules[target]
				if r == nil {
					r = &makeRule{}
					m.rules[target] = r
					m.order = append(m.order, target)
				}
				r.deps = append(r.deps, strings.Fields(right)...)
				if strings.TrimSpace(inline) != "" {
					r.lines = append(r.lines, inline)
				}
				current = append(current, target)
			}
		}
	}
	return oneShell
}

// outside is where c is first out of every parenthesis, -1 if nowhere.
func outside(text string, c byte) int {
	depth := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '(', '{':
			depth++
		case ')', '}':
			depth--
		case c:
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// shellSetting notes a variable that changes what runs the recipes.
func (m *makeReader) shellSetting(name, value string) {
	switch value = strings.TrimSpace(value); name {
	case "SHELL", "MAKESHELL":
		m.unsure = m.unsure || !posixShell.MatchString(value)
	case ".SHELLFLAGS":
		m.unsure = m.unsure || slices.ContainsFunc(strings.Fields(value), func(f string) bool { return !shellFlag.MatchString(f) })
	case ".RECIPEPREFIX", "PATH":
		m.unsure = true
	}
}

func (m *makeReader) assign(name, op, value string) {
	m.shellSetting(name, value)
	switch op {
	case "!=":
		m.commands = append(m.commands, m.expand(value, nil, 0)...)
		value = functionLeft
	case "+=":
		if old := m.vars[name]; len(old) > 0 {
			value = old[len(old)-1] + " " + value
		}
	}
	// every value it is given is read: which one holds is not worked out
	if !slices.Contains(m.vars[name], value) {
		m.vars[name] = append(m.vars[name], value)
	}
}

func (m *makeReader) defaultGoal() string {
	if v := m.vars[".DEFAULT_GOAL"]; len(v) > 0 {
		return strings.TrimSpace(v[len(v)-1])
	}
	for _, t := range m.order {
		if !strings.Contains(t, "%") && (!strings.HasPrefix(t, ".") || strings.Contains(t, "/")) {
			return t
		}
	}
	return ""
}

// stem is what the % of a pattern stands for in name.
func stem(pattern, name string) (string, bool) {
	head, tail, ok := strings.Cut(pattern, "%")
	if !ok || len(name) <= len(head)+len(tail) || !strings.HasPrefix(name, head) || !strings.HasSuffix(name, tail) {
		return "", false
	}
	return name[len(head) : len(name)-len(tail)], true
}

// run adds the commands of goal and of what it depends on.
func (m *makeReader) run(goal string, oneShell bool) {
	done := map[string]bool{}
	var visit func(name string)
	visit = func(name string) {
		if done[name] {
			return
		}
		done[name] = true
		var deps, lines []string
		auto := map[string]string{"@": name}
		r := m.rules[name]
		known := r != nil
		if known {
			deps, lines = r.deps, r.lines
		}
		if len(lines) == 0 {
			for _, p := range m.order {
				s, ok := stem(p, name)
				if !ok {
					continue
				}
				known, auto["*"] = true, s
				for _, d := range m.rules[p].deps {
					deps = append(deps, strings.ReplaceAll(d, "%", s))
				}
				lines = append(lines, m.rules[p].lines...)
			}
		}
		if !known {
			m.unsure = m.unsure || name == goal
			if d := m.rules[".DEFAULT"]; d != nil {
				lines = d.lines
			}
		}
		var needed []string
		for _, d := range deps {
			for _, v := range m.expand(d, nil, 0) {
				for _, f := range strings.Fields(v) {
					switch {
					case f == "|":
					case strings.Contains(f, filesLeft): // any pattern may make them
						for _, p := range m.order {
							if strings.Contains(p, "%") {
								m.recipe(m.rules[p].lines, map[string]string{"@": functionLeft, "<": functionLeft, "^": functionLeft, "*": functionLeft}, oneShell)
							}
						}
					case strings.Contains(f, "$"):
						m.unsure = true
					default:
						needed = append(needed, f)
					}
				}
			}
		}
		for _, d := range needed {
			visit(d)
		}
		if len(needed) > 0 {
			auto["<"] = needed[0]
		}
		auto["^"] = strings.Join(needed, " ")
		auto["+"], auto["?"] = auto["^"], auto["^"]
		m.recipe(lines, auto, oneShell)
	}
	visit(goal)
}

// recipe adds the commands of the lines of a recipe.
func (m *makeReader) recipe(lines []string, auto map[string]string, oneShell bool) {
	const prefix = " \t@+-"
	if oneShell && len(lines) > 0 {
		lines = []string{strings.TrimLeft(strings.Join(lines, "\n"), prefix)}
	}
	for _, line := range lines {
		for _, v := range m.expand(strings.TrimLeft(line, prefix), auto, 0) {
			if v = strings.TrimLeft(v, prefix); v != "" {
				m.commands = append(m.commands, v)
			}
		}
	}
}

// expand puts in text the values of its variables, in every way it may be read.
func (m *makeReader) expand(text string, auto map[string]string, depth int) []string {
	out := []string{""}
	add := func(values ...string) {
		if len(out)*len(values) > variantsMax {
			m.unsure = true
			values = values[:1]
		}
		var next []string
		for _, head := range out {
			for _, v := range values {
				next = append(next, head+v)
			}
		}
		out = next
	}
	for i := 0; i < len(text); i++ {
		if text[i] != '$' || i+1 >= len(text) {
			add(text[i : i+1])
			continue
		}
		i++
		name := text[i : i+1]
		switch text[i] {
		case '$':
			add("$")
			continue
		case '(', '{':
			closed := closingParen(text, i)
			if closed < 0 {
				m.unsure = true
				return out
			}
			name, i = text[i+1:closed], closed
		}
		add(m.value(name, auto, depth)...)
	}
	return out
}

func closingParen(text string, open int) int {
	depth := 0
	for i := open; i < len(text); i++ {
		switch text[i] {
		case '(', '{':
			depth++
		case ')', '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// value is what a reference to a variable or a function of make leaves.
func (m *makeReader) value(name string, auto map[string]string, depth int) []string {
	if depth >= nestedMax {
		m.unsure = true
		return []string{functionLeft}
	}
	if at := strings.IndexAny(name, " \t"); at >= 0 {
		function, args := name[:at], name[at+1:]
		switch function {
		case "info", "warning", "error":
			return []string{""}
		case "call", "eval", "if", "foreach", "or", "and", "value", "file", "guile", "let", "intcmp":
			m.unsure = true
			return []string{functionLeft}
		}
		read := m.expand(args, auto, depth+1)
		switch function {
		case "shell":
			m.commands = append(m.commands, read...)
			return []string{filesLeft}
		case "wildcard", "patsubst":
			return []string{filesLeft}
		}
		return []string{functionLeft}
	}
	switch {
	case strings.Contains(name, ":"):
		return []string{filesLeft}
	case strings.Contains(name, "$"):
		m.unsure = true
		return []string{functionLeft}
	}
	if v, ok := auto[name]; ok {
		return []string{v}
	}
	values := m.vars[name]
	if v, ok := m.assigned[name]; ok {
		values = []string{v}
	}
	if len(values) == 0 {
		if v, ok := makeBuiltins[name]; ok {
			return []string{v}
		}
		return []string{"${" + name + "}"}
	}
	var out []string
	for _, v := range values {
		for _, read := range m.expand(v, auto, depth+1) {
			if !slices.Contains(out, read) {
				out = append(out, read)
			}
		}
	}
	return out
}

var (
	justAssignment = regexp.MustCompile(`^(?:export[ \t]+)?([A-Za-z_][\w-]*)[ \t]*:=[ \t]*(.*)$`)
	justAlias      = regexp.MustCompile(`^alias[ \t]+([\w-]+)[ \t]*:=[ \t]*([\w-]+)`)
	justHeader     = regexp.MustCompile(`^@?([A-Za-z_][\w-]*)(.*)$`)
	justLiteral    = regexp.MustCompile(`^"([^"\\]*)"$|^'([^']*)'$`)
	justShell      = regexp.MustCompile(`^set[ \t]+shell[ \t]*:=[ \t]*\[[ \t]*["'](ba)?sh["']`)
	justSetting    = regexp.MustCompile(`^set[ \t]+(windows-)?(shell|powershell)\b`)
	justParameter  = regexp.MustCompile(`[*+$]?([A-Za-z_][\w-]*)(?:[ \t]*=[ \t]*("[^"]*"|'[^']*'|[^\s]+))?`)
	justDependency = regexp.MustCompile(`\([ \t]*([\w-]+)[^()]*\)|([\w-]+)`)
	justBraces     = regexp.MustCompile(`\{\{(.*?)\}\}`)
	justShebang    = regexp.MustCompile(`^#!.*\b(ba|z)?sh\b`)
)

type justRecipe struct {
	params, deps string
	lines        []string
}

// justRecipes are the commands just runs for goal, "" for the default recipe.
// params are what the command gives to it.
func justRecipes(content, goal string, assigned, params []string) (commands []string, sure bool) {
	sure = true
	var current *justRecipe
	var first string
	recipes, aliases, vars := map[string]*justRecipe{}, map[string]string{}, map[string]string{}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		for continues(line) && i+1 < len(lines) {
			i++
			line = line[:len(line)-1] + strings.TrimLeft(lines[i], " \t")
		}
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if current != nil {
				current.lines = append(current.lines, t)
			}
			continue
		}
		current = nil
		switch {
		case strings.HasPrefix(t, "#"):
		case strings.HasPrefix(t, "["):
			sure = sure && !strings.Contains(t, "script")
		case strings.HasPrefix(t, "set "):
			sure = sure && (!justSetting.MatchString(t) || justShell.MatchString(t))
		case justAlias.MatchString(t):
			a := justAlias.FindStringSubmatch(t)
			aliases[a[1]] = a[2]
		case justAssignment.MatchString(t):
			a := justAssignment.FindStringSubmatch(t)
			value := functionLeft
			if l := justLiteral.FindStringSubmatch(a[2]); l != nil {
				value = l[1] + l[2]
			} else if strings.HasPrefix(a[2], "`") {
				commands = append(commands, strings.Trim(a[2], "`"))
			}
			vars[a[1]] = value
		default:
			h := justHeader.FindStringSubmatch(t)
			if h == nil {
				sure = false
				continue
			}
			colon := outside(h[2], ':')
			if colon < 0 {
				continue // import and the like
			}
			current = &justRecipe{params: h[2][:colon], deps: h[2][colon+1:]}
			recipes[h[1]] = current
			if first == "" {
				first = h[1]
			}
		}
	}
	for _, a := range assigned {
		name, value, _ := strings.Cut(a, "=")
		vars[name] = value
	}
	if goal == "" {
		goal = first
	}
	if to, ok := aliases[goal]; ok {
		goal = to
	}

	done := map[string]bool{}
	var visit func(name string, given []string)
	visit = func(name string, given []string) {
		r := recipes[name]
		if r == nil {
			sure = false
			return
		}
		if done[name] {
			return
		}
		done[name] = true
		for _, d := range justDependency.FindAllStringSubmatch(r.deps, -1) {
			visit(d[1]+d[2], nil)
		}
		values := map[string]string{}
		for _, p := range justParameter.FindAllStringSubmatch(r.params, -1) {
			switch value := strings.Trim(p[2], `"'`); {
			case len(given) > 0: // which one each takes is not worked out
				values[p[1]] = strings.Join(given, " ")
			case name != goal && p[2] == "":
				values[p[1]] = "${" + p[1] + "}"
			default:
				values[p[1]] = value
			}
		}
		put := func(line string) string {
			return justBraces.ReplaceAllStringFunc(line, func(found string) string {
				expr := strings.TrimSpace(found[2 : len(found)-2])
				if v, ok := values[expr]; ok {
					return v
				}
				if v, ok := vars[expr]; ok {
					return v
				}
				return functionLeft
			})
		}
		switch {
		case len(r.lines) == 0:
		case strings.HasPrefix(r.lines[0], "#!"):
			sure = sure && justShebang.MatchString(r.lines[0])
			commands = append(commands, put(strings.Join(r.lines[1:], "\n")))
		default:
			for _, line := range r.lines {
				if line = strings.TrimLeft(put(line), " \t@-"); line != "" && !strings.HasPrefix(line, "#") {
					commands = append(commands, line)
				}
			}
		}
	}
	if goal != "" {
		visit(goal, params)
	}
	return commands, sure
}
