package filter

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Harm tells the commands that destroy something: the ones that delete, write
// over a file that exists or discard work of git. It reads the command as it is
// written, wherever in it the harm is: what a script or a program does by itself
// is not seen. A destination that cannot be told before running counts as
// written over.

// HarmKind is what a command destroys, "" for one that destroys nothing seen.
type HarmKind string

// The kinds of harm.
const (
	Deletes    HarmKind = "delete"
	Overwrites HarmKind = "overwrite"
	Discards   HarmKind = "discard" // work of git
	Unknown    HarmKind = "unknown" // what it runs cannot be told: it may delete
)

// Harm is what command does, run by bash in dir, which is absolute. exists tells
// whether there is something at an absolute path, and whether it is a folder.
func Harm(command, dir string, exists func(path string) (found, folder bool)) HarmKind {
	return Risks(command, dir, exists).Harm
}

// dialect is how the text of a command is read.
type dialect int

const (
	inBash dialect = iota
	inCmd
	inPowerShell
)

type harmWord struct {
	text string
	open bool // what it is cannot be told: a variable, a glob, a substitution
}

type harmRedirect struct {
	op     string
	target harmWord
}

type harmCommand struct {
	paren     int // +1 or -1 for what opens or closes a group, which has nothing else
	words     []harmWord
	redirects []harmRedirect
	stdin     string       // of a heredoc or a here-string
	from      *harmCommand // the one whose output a pipe brings in
	subs      [][]*harmCommand
	procs     []procSub // the <( ) among them
	called    bool      // by the & of PowerShell
}

type procSub struct {
	at, sub int // the words before it, and which of the subs it is
}

type heredoc struct {
	of      *harmCommand
	end     string
	literal bool
}

type harmLexer struct {
	src     string
	pos     int
	sh      dialect
	out     []*harmCommand
	cmd     *harmCommand
	word    []byte
	has     bool
	open    bool
	quoted  bool
	pending string // the redirection that waits for its target
	docs    []heredoc
	from    *harmCommand // the one before a pipe, for the next
	called  bool         // the next command follows a &
	// unclosed reports a quote that is not closed
	unclosed bool
}

func (l *harmLexer) current() *harmCommand {
	if l.cmd == nil {
		l.cmd = &harmCommand{from: l.from, called: l.called}
		l.from, l.called = nil, false
		l.out = append(l.out, l.cmd)
	}
	return l.cmd
}

func (l *harmLexer) add(s string) {
	l.word = append(l.word, s...)
	l.has = true
}

// endWord puts the word being read where it goes.
func (l *harmLexer) endWord() {
	if !l.has {
		return
	}
	w := harmWord{text: string(l.word), open: l.open}
	quoted := l.quoted
	l.word, l.has, l.open, l.quoted = l.word[:0], false, false, false
	c := l.current()
	switch op := l.pending; op {
	case "":
		c.words = append(c.words, w)
	case "<<", "<<-":
		l.docs = append(l.docs, heredoc{of: c, end: w.text, literal: quoted})
	case "<<<":
		c.stdin += w.text + "\n"
	default:
		c.redirects = append(c.redirects, harmRedirect{op, w})
	}
	l.pending = ""
}

func (l *harmLexer) endCommand() {
	l.endWord()
	l.cmd, l.pending = nil, ""
}

func (l *harmLexer) group(paren int) {
	l.endCommand()
	l.out = append(l.out, &harmCommand{paren: paren})
}

func (l *harmLexer) next(n int) byte { return at(l.src, l.pos+n) }

// substitution reads what is run inside the word, up to its closing parenthesis.
// l.pos is at that opening one.
func (l *harmLexer) substitution() {
	child := &harmLexer{src: l.src, pos: l.pos + 1, sh: l.sh}
	child.run(true)
	l.pos = child.pos
	l.unclosed = l.unclosed || child.unclosed
	c := l.current()
	c.subs = append(c.subs, child.out)
}

// skipArithmetic leaves l.pos on the last parenthesis of a (( )).
func (l *harmLexer) skipArithmetic() {
	depth := 0
	for ; l.pos < len(l.src); l.pos++ {
		switch l.src[l.pos] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return
			}
		}
	}
}

// expansion reads what starts with a $ or, in bash, a backtick. It reports
// whether there was one at l.pos.
func (l *harmLexer) expansion() bool {
	switch ch := l.src[l.pos]; {
	case ch == '`' && l.sh == inBash:
		end := l.pos + 1
		for end < len(l.src) && l.src[end] != '`' {
			if l.src[end] == '\\' {
				end++
			}
			end++
		}
		child := &harmLexer{src: l.src[l.pos+1 : min(end, len(l.src))], sh: l.sh}
		child.run(false)
		l.unclosed = l.unclosed || child.unclosed || end >= len(l.src)
		c := l.current()
		c.subs = append(c.subs, child.out)
		l.pos = end
		l.add("`")
	case ch == '$' && l.next(1) == '(' && l.next(2) == '(':
		l.pos++
		l.skipArithmetic()
		l.add("$")
	case ch == '$' && l.next(1) == '(':
		l.pos++
		l.substitution()
		l.add("$()")
	case ch == '$' && l.sh != inCmd && (l.next(1) == '{' || l.next(1) == '_' || isIdentStart(l.next(1)) || strings.IndexByte("0123456789@*#?!$", l.next(1)) >= 0):
		l.add("$")
	case ch == '%' && l.sh == inCmd && strings.IndexByte(l.src[l.pos+1:], '%') > 0:
		l.add("%")
	default:
		return false
	}
	l.open = true
	return true
}

// ansi reads a $'...' of bash, where a backslash escapes what follows, the quote
// too. l.pos is at the $.
func (l *harmLexer) ansi() {
	l.has, l.quoted = true, true
	for l.pos += 2; l.pos < len(l.src) && l.src[l.pos] != '\''; l.pos++ {
		if l.src[l.pos] != '\\' || l.pos+1 >= len(l.src) {
			l.add(l.src[l.pos : l.pos+1])
			continue
		}
		l.pos++
		switch n := l.src[l.pos]; n {
		case 'n':
			l.add("\n")
		case 't':
			l.add("\t")
		case '\\', '\'', '"', '?':
			l.add(l.src[l.pos : l.pos+1])
		default:
			l.add(l.src[l.pos-1 : l.pos+1])
			l.open = true // a code: what it stands for is not worked out
		}
	}
	l.unclosed = l.unclosed || l.pos >= len(l.src)
}

func (l *harmLexer) escape() byte {
	switch l.sh {
	case inCmd:
		return '^'
	case inPowerShell:
		return '`'
	}
	return '\\'
}

func (l *harmLexer) quote(q byte) {
	l.has, l.quoted = true, true
	for l.pos++; l.pos < len(l.src) && l.src[l.pos] != q; l.pos++ {
		ch := l.src[l.pos]
		if q == '"' {
			if ch == l.escape() && l.sh != inCmd {
				n := l.next(1)
				if n == '\n' {
					l.pos++
					continue
				}
				if l.sh == inPowerShell || strings.IndexByte("$`\"\\", n) >= 0 && n != 0 {
					l.pos++
					l.add(l.src[l.pos : l.pos+1])
					continue
				}
			}
			if l.expansion() {
				continue
			}
		}
		l.add(l.src[l.pos : l.pos+1])
	}
	l.unclosed = l.unclosed || l.pos >= len(l.src)
}

// bodies reads the heredocs that were opened in the line that ends at l.pos.
func (l *harmLexer) bodies() {
	for _, d := range l.docs {
		var body []string
		for l.pos+1 < len(l.src) {
			line, _, more := strings.Cut(l.src[l.pos+1:], "\n")
			l.pos += len(line)
			if more {
				l.pos++
			}
			if jsTrim(line) == d.end {
				break
			}
			body = append(body, line)
		}
		text := strings.Join(body, "\n")
		d.of.stdin += text + "\n"
		if d.literal {
			continue
		}
		// what a body that is not quoted substitutes is run
		for i := strings.Index(text, "$("); i >= 0; {
			child := &harmLexer{src: text, pos: i + 2, sh: l.sh}
			child.run(true)
			d.of.subs = append(d.of.subs, child.out)
			j := strings.Index(text[min(child.pos, len(text)):], "$(")
			if j < 0 {
				break
			}
			i = child.pos + j
		}
		for i := 0; i < len(text); i++ {
			switch text[i] {
			case '\\':
				i++
			case '`':
				child := &harmLexer{src: text, pos: i, sh: inBash}
				child.expansion()
				d.of.subs = append(d.of.subs, child.cmd.subs...)
				i = child.pos
			}
		}
	}
	l.docs = nil
}

// run reads from l.pos to the end or, inside a substitution, to the parenthesis
// that closes it, where l.pos is left.
func (l *harmLexer) run(inside bool) {
	depth := 0
	for ; l.pos < len(l.src); l.pos++ {
		ch := l.src[l.pos]
		// inside [[ ]] a > compares
		test := l.cmd != nil && len(l.cmd.words) > 0 && l.cmd.words[0].text == "[[" && l.cmd.words[len(l.cmd.words)-1].text != "]]" &&
			string(l.word) != "]]" // the closing one, with what follows stuck to it
		switch {
		case ch == l.escape():
			if l.pos++; l.pos >= len(l.src) || l.src[l.pos] == '\n' {
				continue
			}
			if l.src[l.pos] == '\r' && l.next(1) == '\n' {
				l.pos++
				continue
			}
			l.add(l.src[l.pos : l.pos+1])
			l.quoted = true
		case ch == '"' || ch == '\'' && l.sh != inCmd:
			l.quote(ch)
		case ch == '$' && l.next(1) == '\'' && l.sh == inBash:
			l.ansi()
		case l.expansion():
		case ch == ' ' || ch == '\t' || ch == '\r':
			l.endWord()
		case ch == '\n':
			l.endCommand()
			l.bodies()
		case ch == '#' && !l.has && l.sh != inCmd:
			for l.next(1) != '\n' && l.pos+1 < len(l.src) {
				l.pos++
			}
		case test && (ch == '>' || ch == '<' || ch == '&' || ch == '|' || ch == '(' || ch == ')'):
			l.add(l.src[l.pos : l.pos+1])
		case ch == '>' || ch == '<':
			l.redirect()
		case ch == '&' && l.next(1) == '>':
			l.endWord()
			l.pos++
			l.pending = "&>"
			if l.next(1) == '>' {
				l.pos++
				l.pending = "&>>"
			}
		case ch == '|' && l.next(1) != '|':
			l.endWord()
			from := l.cmd
			if from == nil { // of a group: what it writes is not read
				from = &harmCommand{}
			}
			l.endCommand()
			l.from = from
			if l.next(1) == '&' {
				l.pos++
			}
		case ch == '|':
			l.pos++
			l.endCommand()
		case ch == '&' || ch == ';' && l.sh != inCmd:
			l.endCommand()
			l.called = l.sh == inPowerShell && ch == '&'
		case ch == '(':
			if l.sh == inBash && !l.has && l.next(1) == '(' {
				l.skipArithmetic()
				continue
			}
			depth++
			l.group(1)
		case ch == ')':
			if depth == 0 && inside {
				l.endCommand()
				return
			}
			depth--
			l.group(-1)
		case (ch == '{' || ch == '}') && l.sh == inPowerShell:
			l.endCommand()
		default:
			switch {
			case ch == '*' || ch == '?':
				l.open = true
			case ch == '~' && !l.has:
				l.open = true
			case ch == '[' && l.has:
				l.open = true
			case ch == '}' && braces.Match(l.word):
				l.open = true
			}
			l.add(l.src[l.pos : l.pos+1])
		}
	}
	l.endCommand()
}

var braces = regexp.MustCompile(`\{[^{}]*(,|\.\.)[^{}]*$`)

// redirect reads the operator at l.pos, a < or a >.
func (l *harmLexer) redirect() {
	ch := l.src[l.pos]
	// the number of a descriptor is not a word
	if l.has && !l.quoted && allDigits.Match(l.word) {
		l.word, l.has = l.word[:0], false
	}
	l.endWord()
	if l.next(1) == '(' { // what is read from or written to a command
		l.pos++
		l.substitution()
		if c := l.current(); ch == '<' {
			c.procs = append(c.procs, procSub{len(c.words), len(c.subs) - 1})
		}
		return
	}
	op := string(ch)
	for l.next(1) == ch {
		l.pos++
		op += string(ch)
	}
	if n := l.next(1); ch == '>' && (n == '|' || n == '&') || op == "<<" && n == '-' || op == "<" && (n == '&' || n == '>') {
		l.pos++
		op += string(n)
	}
	l.current()
	l.pending = op
}

// place is where the commands run.
type place struct {
	dirs []string // any of them, after a cd that may fail
	lost bool     // it cannot be told
}

type harmer struct {
	exists      func(string) (bool, bool)
	depth       int
	client, sql bool // a client of a database, and an order that destroys in it
	unread      bool // a pipe brings to the command what cannot be told

	risk      Risk
	around    context  // of the command about to be read
	offset    int      // the words that were taken off before it
	called    bool     // it follows a & of PowerShell
	away      int      // inside another machine or a container, whose files are not these
	fetched   int      // the downloads read so far
	executed  int      // the orders of PowerShell to run a text
	downloads []string // the files they leave
}

var (
	sqlHarm    = regexp.MustCompile(`(?i)\b(drop\s+(table|database|schema|view|materialized\s+view|index|column|user|role)\b|truncate\s+(table\s+)?[\w"\x60.]+|delete\s+from\b)`)
	sqlClients = []string{"psql", "mysql", "mariadb", "sqlite3", "sqlite", "sqlcmd", "duckdb", "cockroach", "clickhouse-client", "usql", "mongosh"}
	shells     = []string{"bash", "sh", "zsh", "dash", "ksh"}
)

// maxNested is how many commands inside commands are read.
const maxNested = 16

func (h *harmer) script(text string, sh dialect, where place) HarmKind {
	if h.depth++; h.depth > maxNested {
		h.risk.Unclear = true
		return Overwrites
	}
	defer func() { h.depth-- }()
	l := &harmLexer{src: text, sh: sh}
	l.run(false)
	h.risk.Unclear = h.risk.Unclear || l.unclosed
	fetched, executed := h.fetched, h.executed
	found := h.commands(l.out, sh, where)
	// in PowerShell what is downloaded reaches iex through parentheses too
	if sh == inPowerShell {
		lower := strings.ToLower(text)
		runs := h.executed > executed || strings.Contains(lower, "[scriptblock]")
		if runs && (h.fetched > fetched || strings.Contains(lower, ".downloadstring(")) {
			h.risk.Downloaded = true
		}
	}
	return found
}

func (h *harmer) commands(list []*harmCommand, sh dialect, where place) (first HarmKind) {
	var outer []place
	keep := func(found HarmKind) { first = worse(first, found) }
	earlier := false // something before downloads
	for _, c := range list {
		switch {
		case c.paren > 0:
			outer = append(outer, where)
		case c.paren < 0:
			if n := len(outer); n > 0 {
				where, outer = outer[n-1], outer[:n-1]
			}
		}
		for _, sub := range c.subs {
			keep(h.commands(sub, sh, where))
		}
		around := surroundings(c, earlier)
		earlier = earlier || fetches([]*harmCommand{c})
		h.sql = h.sql || sqlHarm.MatchString(c.stdin) || slices.ContainsFunc(c.words, func(w harmWord) bool { return sqlHarm.MatchString(w.text) })
		for _, r := range c.redirects {
			switch r.op {
			case ">", ">|", "&>":
			case ">&":
				if r.target.text == "-" || allDigits.MatchString(r.target.text) {
					continue
				}
			case ">>", "&>>", "<>":
				h.write(r.target, where)
				continue
			case "<":
				around.piped = around.piped || h.downloadedFile(r.target, where)
				around.input = &r.target
				continue
			default:
				continue
			}
			h.write(r.target, where)
			if around.piped || around.subbed || fetches([]*harmCommand{c}) {
				h.download(r.target, where)
			}
			if h.over(r.target, where) {
				keep(Overwrites)
			}
		}
		// what a downloaded file has, through a pipe
		for from := c.from; from != nil; from = from.from {
			around.piped = around.piped || slices.ContainsFunc(from.words, func(w harmWord) bool { return h.downloadedFile(w, where) })
		}
		if around.piped {
			// what saves what comes through the pipe leaves a downloaded file
			if words := unwrap(c.words); len(words) > 0 && commandName(words[0].text) == "tee" {
				for _, w := range operands(words[1:]) {
					h.download(w, where)
				}
			}
		}
		stdin := c.stdin
		h.unread = false
		if stdin == "" && c.from != nil {
			text, ok := written(c.from)
			stdin, h.unread = text, !ok
		}
		h.around, h.offset, h.called = around, len(c.words)-len(unwrap(c.words)), c.called
		keep(h.run(c.words, stdin, sh, &where))
	}
	return first
}

// worse is the harm to tell of two: the first one seen, and what cannot be told
// only if there is no other.
func worse(a, b HarmKind) HarmKind {
	if a == "" || a == Unknown && b != "" {
		return b
	}
	return a
}

// written is what a command writes to a pipe, if it can be told from how it is
// written.
func written(c *harmCommand) (string, bool) {
	words := unwrap(c.words)
	if len(words) == 0 || slices.ContainsFunc(words, func(w harmWord) bool { return w.open }) {
		return "", false
	}
	args := words[1:]
	switch commandName(words[0].text) {
	case "echo":
		for len(args) > 0 && (args[0].text == "-n" || args[0].text == "-e" || args[0].text == "-E") {
			args = args[1:]
		}
		return strings.ReplaceAll(joined(args), `\n`, "\n"), true
	case "printf":
		if len(args) > 0 && args[0].text == "--" {
			args = args[1:]
		}
		if len(args) == 0 || args[0].text == "-v" {
			return "", false
		}
		return printed(args[0].text, args[1:])
	case "cat":
		// a heredoc and nothing else
		if c.stdin != "" && c.from == nil && len(operands(args)) == 0 {
			return c.stdin, true
		}
	}
	return "", false
}

// printed is what printf writes, if its format only has %s.
func printed(format string, args []harmWord) (string, bool) {
	format = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(format)
	var out strings.Builder
	for used := 0; ; {
		before := used
		for i := 0; i < len(format); i++ {
			if format[i] != '%' {
				out.WriteByte(format[i])
				continue
			}
			switch i++; at(format, i) {
			case '%':
				out.WriteByte('%')
			case 's', 'b':
				if used < len(args) {
					out.WriteString(args[used].text)
					used++
				}
			default:
				return "", false
			}
		}
		if used >= len(args) || used == before {
			return out.String(), true
		}
	}
}

// input reads what an interpreter takes from its input.
func (h *harmer) input(stdin string, sh dialect, where place) HarmKind {
	if h.unread {
		h.risk.Unclear = true // also when another harm is the one told
		return Unknown
	}
	return h.script(stdin, sh, where)
}

var msysDrive = regexp.MustCompile(`^/([A-Za-z])(/.*)?$`)

// paths are the ones a word may name from where; false if it cannot be told.
func (h *harmer) paths(w harmWord, where place) ([]string, bool) {
	p := w.text
	if w.open || p == "" {
		return nil, false
	}
	if runtime.GOOS == "windows" {
		// as Git Bash writes them
		if m := msysDrive.FindStringSubmatch(p); m != nil {
			p = strings.ToUpper(m[1]) + `:\` + strings.TrimPrefix(m[2], "/")
		} else if p == "/tmp" || strings.HasPrefix(p, "/tmp/") {
			p = filepath.Join(os.TempDir(), p[len("/tmp"):])
		} else if p[0] == '/' && !strings.HasPrefix(p, "//") {
			return nil, false // where Git Bash mounts it is not known
		} else if p[0] == '\\' && !strings.HasPrefix(p, `\\`) && len(where.dirs) > 0 {
			p = filepath.VolumeName(where.dirs[0]) + p
		}
	}
	if filepath.IsAbs(p) {
		return []string{filepath.Clean(p)}, true
	}
	if where.lost {
		return nil, false
	}
	out := make([]string, 0, len(where.dirs))
	for _, dir := range where.dirs {
		out = append(out, filepath.Join(dir, p))
	}
	return out, true
}

// over reports whether writing to the word writes over a file.
func (h *harmer) over(w harmWord, where place) bool {
	switch t := strings.ToLower(w.text); {
	case t == "$null": // of PowerShell
		return false
	case !w.open && (t == "" || t == "nul" || t == "/dev/null" || t == "/dev/tty" || strings.HasPrefix(t, "/dev/std") || strings.HasPrefix(t, "/dev/fd/")):
		return false
	}
	paths, ok := h.paths(w, where)
	return !ok || slices.ContainsFunc(paths, func(p string) bool {
		found, folder := h.exists(p)
		return found && !folder
	})
}

func (h *harmer) anyOver(words []harmWord, where place) HarmKind {
	if slices.ContainsFunc(words, func(w harmWord) bool { return h.over(w, where) }) {
		return Overwrites
	}
	return ""
}

func (h *harmer) isFolder(w harmWord, where place) bool {
	paths, _ := h.paths(w, where)
	return slices.ContainsFunc(paths, func(p string) bool {
		_, folder := h.exists(p)
		return folder
	})
}

// into reports whether copying or moving the sources to dest writes over
// something.
func (h *harmer) into(srcs []harmWord, dest harmWord, folder bool, where place) HarmKind {
	if dest.open {
		return Overwrites
	}
	folder = folder || len(srcs) > 1 || strings.HasSuffix(dest.text, "/") || strings.HasSuffix(dest.text, `\`)
	if !h.isFolder(dest, where) {
		if _, ok := h.paths(dest, where); !ok {
			return Overwrites
		}
		if folder {
			return "" // there is nothing there yet
		}
		return h.anyOver([]harmWord{dest}, where)
	}
	for _, src := range srcs {
		name := lastPathElem(src.text)
		if src.open || name == "." || name == ".." {
			return Overwrites
		}
		paths, ok := h.paths(harmWord{text: strings.TrimRight(dest.text, `/\`) + "/" + name}, where)
		if !ok || slices.ContainsFunc(paths, func(p string) bool {
			found, _ := h.exists(p)
			return found
		}) {
			return Overwrites
		}
	}
	return ""
}

// commandName is the program a word runs, without its folder nor its extension.
func commandName(word string) string {
	n := strings.ToLower(lastPathElem(word))
	for _, ext := range []string{".exe", ".cmd", ".bat"} {
		n = strings.TrimSuffix(n, ext)
	}
	return n
}

// options are the words after the leading ones that start with a dash; the
// ones in valued take the next word too.
func options(words []harmWord, valued ...string) []harmWord {
	for len(words) > 0 && len(words[0].text) > 1 && words[0].text[0] == '-' {
		n := 1
		if slices.Contains(valued, words[0].text) {
			n = 2
		}
		words = words[min(n, len(words)):]
	}
	return words
}

// unwrap takes off what only runs what follows.
func unwrap(words []harmWord) []harmWord {
	for len(words) > 0 {
		w := words[0].text
		if isAssignment(w) {
			words = words[1:]
			continue
		}
		rest := words[1:]
		switch commandName(w) {
		case "then", "do", "else", "if", "elif", "while", "until", "!", "{", "}":
			words = rest
		case "sudo", "doas":
			words = options(rest, "-u", "-g", "-h", "-p", "-C", "-r", "-t", "-U", "--user", "--group")
		case "env":
			words = options(rest, "-u", "-C", "--unset", "--chdir")
		case "command":
			if len(rest) > 0 && (rest[0].text == "-v" || rest[0].text == "-V") {
				return nil // it only tells where it is
			}
			words = options(rest)
		case "exec", "time", "nohup", "setsid", "builtin", "busybox", "stdbuf", "winpty":
			words = options(rest, "-a")
		case "nice", "ionice":
			words = options(rest, "-n", "-c")
		case "timeout":
			rest = options(rest, "-s", "-k", "--signal", "--kill-after")
			words = rest[min(1, len(rest)):] // the duration
		case "rtk":
			if len(rest) > 0 && rest[0].text == "proxy" {
				rest = rest[1:]
			}
			words = rest
		case "xargs":
			rest = options(rest, "-I", "-n", "-P", "-L", "-d", "-E", "-s", "-a")
			// what it adds comes from the input
			words = slices.Clone(rest)
			for i := range words {
				words[i].open = words[i].open || words[i].text == "{}"
			}
			if len(words) > 0 {
				words = append(words, harmWord{text: "{}", open: true})
			}
			return words
		default:
			return words
		}
	}
	return words
}

// has reports whether one of the words is one of those.
func has(words []harmWord, those ...string) bool {
	return slices.ContainsFunc(words, func(w harmWord) bool { return slices.Contains(those, w.text) })
}

// short reports whether that letter is in a group of short options.
func short(words []harmWord, letter byte) bool {
	return slices.ContainsFunc(words, func(w harmWord) bool {
		return len(w.text) > 1 && w.text[0] == '-' && hasLetterRunWith(w.text, letter)
	})
}

func operands(words []harmWord) []harmWord {
	var out []harmWord
	for _, w := range words {
		if !strings.HasPrefix(w.text, "-") || w.text == "-" {
			out = append(out, w)
		}
	}
	return out
}

func joined(words []harmWord) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = w.text
		if len(words) > 1 && strings.ContainsAny(w.text, " \t") {
			out[i] = `"` + w.text + `"`
		}
	}
	return strings.Join(out, " ")
}

// run tells the harm of one command, and follows where a cd leaves.
func (h *harmer) run(words []harmWord, stdin string, sh dialect, where *place) HarmKind {
	// what surrounds it is of this command, not of those it runs
	around, offset, called := h.around, h.offset, h.called
	h.around, h.offset, h.called = context{}, 0, false
	words = unwrap(words)
	if len(words) == 0 {
		return ""
	}
	wrapped := h.note(words, stdin, sh, *where, around, offset, called)
	return worse(wrapped, h.harmOf(words, stdin, sh, where))
}

// harmOf is what the program itself, already unwrapped, destroys.
func (h *harmer) harmOf(words []harmWord, stdin string, sh dialect, where *place) HarmKind {
	name, args := commandName(words[0].text), words[1:]
	h.client = h.client || slices.Contains(sqlClients, name)
	if name == "docker" || name == "podman" || name == "kubectl" || name == "ssh" || name == "docker-compose" {
		h.client = h.client || slices.ContainsFunc(args, func(w harmWord) bool { return slices.Contains(sqlClients, commandName(w.text)) })
	}
	if h.serves(name, args) {
		return Deletes
	}
	switch name {
	case "cd", "chdir", "pushd", "set-location", "push-location", "sl":
		h.move(args, where)
	case "popd", "pop-location":
		where.lost = true
	case "rm", "rmdir", "unlink", "shred", "srm", "del", "erase", "rd", "ri", "remove-item", "remove-itemproperty", "clear-recyclebin", "dropdb":
		if !has(args, "--help", "--version", "-WhatIf") {
			return Deletes
		}
	case "find":
		return h.find(args, sh, *where)
	case "fd", "fdfind":
		return h.fd(args, stdin, sh, *where)
	case "parallel":
		return h.parallel(args, stdin, sh, *where)
	case "trap":
		for len(args) > 0 && (args[0].text == "-p" || args[0].text == "-l" || args[0].text == "--") {
			args = args[1:]
		}
		if len(args) > 1 && args[0].text != "-" {
			return h.script(args[0].text, sh, *where)
		}
	case "iex", "invoke-expression":
		if len(args) > 0 {
			return h.script(joined(args), inPowerShell, *where)
		}
		return h.input(stdin, inPowerShell, *where)
	case "gh":
		rest := options(args, "-R", "--repo", "--hostname")
		if len(rest) > 1 && rest[0].text == "pr" && (rest[1].text == "create" || rest[1].text == "new" || rest[1].text == "merge") {
			h.risk.Pushes, h.risk.Requests = true, true
		}
		if len(rest) > 1 && (rest[0].text == "repo" || rest[0].text == "release") && rest[1].text == "delete" {
			return Deletes
		}
	case "aws":
		i := slices.IndexFunc(args, func(w harmWord) bool { return w.text == "s3" })
		if i >= 0 && i+1 < len(args) && (args[i+1].text == "rm" || args[i+1].text == "rb") && !has(args, "--dryrun") {
			return Deletes
		}
	case "redis-cli":
		flush := func(s string) bool { return strings.EqualFold(s, "flushall") || strings.EqualFold(s, "flushdb") }
		if slices.ContainsFunc(args, func(w harmWord) bool { return flush(w.text) }) || slices.ContainsFunc(jsFields(stdin), flush) {
			return Deletes
		}
	case "rsync":
		if !has(args, "--dry-run") && !short(args, 'n') && slices.ContainsFunc(args, func(w harmWord) bool {
			return strings.HasPrefix(w.text, "--del") || w.text == "--remove-source-files"
		}) {
			return Deletes
		}
	case "robocopy":
		if slices.ContainsFunc(args, func(w harmWord) bool {
			t := strings.ToLower(w.text)
			return t == "/mir" || t == "/purge" || t == "/move" || t == "/mov"
		}) {
			return Deletes
		}
	case "git":
		return h.git(args, *where)
	case "docker", "podman":
		return h.docker(args, stdin, sh, *where)
	case "docker-compose":
		return h.compose(args, stdin, sh, *where)
	case "cp", "mv", "install", "ln":
		if sh == inBash {
			return h.copy(name, args, *where)
		}
		return h.powershell("copy-item", args, sh, *where)
	case "copy", "move", "xcopy", "cpi", "mi":
		if sh != inBash {
			return h.powershell("copy-item", args, sh, *where)
		}
	case "copy-item", "move-item", "set-content", "out-file", "clear-content", "clc", "new-item":
		return h.powershell(name, args, sh, *where)
	case "sc", "ni":
		if sh == inPowerShell {
			return h.powershell(map[string]string{"sc": "set-content", "ni": "new-item"}[name], args, sh, *where)
		}
	case "tee":
		if !has(args, "--append") && !short(args, 'a') {
			return h.anyOver(operands(args), *where)
		}
	case "truncate":
		var files []harmWord
		for i := 0; i < len(args); i++ {
			if t := args[i].text; t == "-s" || t == "-r" {
				i++
			} else if !strings.HasPrefix(t, "-") {
				files = append(files, args[i])
			}
		}
		return h.anyOver(files, *where)
	case "dd":
		for _, a := range args {
			of, ok := strings.CutPrefix(a.text, "of=")
			if !ok {
				continue
			}
			if strings.HasPrefix(of, "/dev/") && of != "/dev/null" && !strings.HasPrefix(of, "/dev/std") {
				return Overwrites // a device
			}
			return h.anyOver([]harmWord{{of, a.open}}, *where)
		}
	case "curl":
		if found := h.anyOver(append(valuesOf(args, "--output"), grouped(args, 'o', curlValued)...), *where); found != "" {
			return found
		}
		return h.remoteNames(args, *where)
	case "wget":
		return h.anyOver(append(valuesOf(args, "--output-document"), grouped(args, 'O', "aAbBDeiIlPQRtTUwXo")...), *where)
	case "bash", "sh", "zsh", "dash", "ksh":
		for i, a := range args {
			if len(a.text) > 1 && a.text[0] == '-' && hasLetterRunWith(a.text, 'c') {
				if rest := options(args[i+1:]); len(rest) > 0 {
					return h.script(rest[0].text, inBash, *where)
				}
				return ""
			}
		}
		rest := operands(options(args, "-o", "-O", "+o", "+O"))
		if len(rest) == 0 || fromInput(rest[0].text) || short(args, 's') {
			return h.input(stdin, inBash, *where)
		}
	case "eval":
		return h.script(joined(args), sh, *where)
	case "ssh":
		rest := options(args, "-i", "-p", "-l", "-o", "-F", "-J", "-L", "-R", "-D")
		if len(rest) > 0 {
			text := stdin
			if len(rest) > 1 {
				text = joined(rest[1:])
			}
			// what comes through a pipe and is not read may be anything
			h.risk.Server = h.risk.Server || !readsOnly(text) || len(rest) == 1 && h.unread
			h.away++
			defer func() { h.away-- }()
			return h.script(text, inBash, place{lost: true})
		}
	case "cmd":
		for i, a := range args {
			if t := strings.ToLower(strings.TrimLeft(a.text, "/")); strings.HasPrefix(a.text, "/") && (t == "c" || t == "k") {
				return h.script(joined(args[i+1:]), inCmd, *where)
			}
		}
		return h.input(stdin, inCmd, *where)
	case "powershell", "pwsh":
		return h.shellOfWindows(args, stdin, *where)
	default:
		if strings.HasPrefix(name, "mkfs") {
			return Deletes
		}
	}
	return ""
}

// valuesOf are the words given to one of those options.
func valuesOf(args []harmWord, those ...string) []harmWord {
	var out []harmWord
	for i, a := range args {
		if slices.Contains(those, a.text) && i+1 < len(args) {
			out = append(out, args[i+1])
		}
		if name, value, ok := strings.Cut(a.text, "="); ok && slices.Contains(those, name) {
			out = append(out, harmWord{value, a.open})
		}
	}
	return out
}

// grouped are the values of a short option, alone or inside a group of them,
// stuck to it or in the next word; those in valued take the rest of the group.
func grouped(args []harmWord, letter byte, valued string) []harmWord {
	var out []harmWord
	for i := 0; i < len(args); i++ {
		t := args[i].text
		if len(t) < 2 || t[0] != '-' || t[1] == '-' {
			continue
		}
		for j := 1; j < len(t); j++ {
			if t[j] != letter && strings.IndexByte(valued, t[j]) < 0 {
				continue
			}
			value := harmWord{t[j+1:], args[i].open}
			if value.text == "" {
				if i+1 >= len(args) {
					break
				}
				i++
				value = args[i]
			}
			if t[j] == letter && value.text != "-" { // - is the output
				out = append(out, value)
			}
			break
		}
	}
	return out
}

// curlValued are the short options of curl that take a value.
const curlValued = "AbcCdDeEFHKmoPQrtTuUwxXyYzh"

// curlLongValued are the long ones whose value could be taken for an address.
var curlLongValued = []string{
	"--output", "--output-dir", "--url", "--header", "--data", "--data-raw", "--data-binary", "--data-ascii", "--data-urlencode",
	"--json", "--form", "--form-string", "--request", "--user", "--user-agent", "--referer", "--cookie", "--cookie-jar",
	"--cacert", "--capath", "--cert", "--key", "--config", "--dump-header", "--upload-file", "--write-out", "--proxy",
	"--proxy-user", "--max-time", "--connect-timeout", "--retry", "--retry-delay", "--retry-max-time", "--range",
	"--continue-at", "--limit-rate", "--max-filesize", "--max-redirs", "--resolve", "--connect-to", "--netrc-file",
	"--trace", "--trace-ascii", "--stderr", "--oauth2-bearer", "--unix-socket", "--interface",
}

// remoteNames tells the harm of a curl that names what it saves after the
// address.
func (h *harmer) remoteNames(args []harmWord, where place) HarmKind {
	var urls []harmWord
	var dir harmWord
	remote, byServer := false, false
	for i := 0; i < len(args); i++ {
		switch t := args[i].text; {
		case t == "--":
			urls = append(urls, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(t, "--"):
			name, text, inline := strings.Cut(t, "=")
			remote = remote || name == "--remote-name" || name == "--remote-name-all"
			byServer = byServer || name == "--remote-header-name"
			if !slices.Contains(curlLongValued, name) {
				continue
			}
			value := harmWord{text, args[i].open}
			if !inline {
				if i+1 >= len(args) {
					continue
				}
				i++
				value = args[i]
			}
			switch name {
			case "--output-dir":
				dir = value
			case "--url":
				urls = append(urls, value)
			}
		case len(t) > 1 && t[0] == '-':
			for j := 1; j < len(t); j++ {
				remote = remote || t[j] == 'O'
				byServer = byServer || t[j] == 'J'
				if strings.IndexByte(curlValued, t[j]) >= 0 {
					if j == len(t)-1 {
						i++
					}
					break
				}
			}
		default:
			urls = append(urls, args[i])
		}
	}
	if !remote {
		return ""
	}
	if byServer || dir.open {
		return Overwrites // the server names it, or the folder cannot be told
	}
	for _, u := range urls {
		name, ok := nameInURL(u)
		if !ok {
			return Overwrites
		}
		if dir.text != "" {
			name = strings.TrimRight(dir.text, `/\`) + "/" + name
		}
		if h.over(harmWord{text: name}, where) {
			return Overwrites
		}
	}
	return ""
}

// nameInURL is the last part of the path of an address; false if it cannot be
// told.
func nameInURL(u harmWord) (string, bool) {
	text := u.text
	if i := strings.IndexAny(text, "?#"); i >= 0 {
		text = text[:i]
	}
	if _, rest, ok := strings.Cut(text, "://"); ok {
		text = rest
	}
	i := strings.LastIndexByte(text, '/')
	name := text[i+1:]
	// curl expands braces and brackets by itself
	return name, !u.open && i >= 0 && name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "{[")
}

// move follows a cd. One that may fail leaves both folders.
func (h *harmer) move(args []harmWord, where *place) {
	for len(args) > 0 && (strings.HasPrefix(args[0].text, "-") && args[0].text != "-" || strings.EqualFold(args[0].text, "/d")) {
		args = args[1:]
	}
	if len(args) == 0 || args[0].text == "-" {
		where.lost = true
		return
	}
	paths, ok := h.paths(args[0], *where)
	if !ok {
		where.lost = true
		return
	}
	sure := !slices.ContainsFunc(paths, func(p string) bool {
		_, folder := h.exists(p)
		return !folder
	})
	if filepath.IsAbs(args[0].text) {
		where.lost = false
	}
	if sure {
		where.dirs = paths
	} else {
		where.dirs = append(slices.Clip(where.dirs), paths...)
	}
}

func (h *harmer) find(args []harmWord, sh dialect, where place) (first HarmKind) {
	for i := 0; i < len(args); i++ {
		switch args[i].text {
		case "-delete":
			first = worse(first, Deletes)
		case "-exec", "-execdir", "-ok", "-okdir":
			var run []harmWord
			for i++; i < len(args) && args[i].text != ";" && args[i].text != "+"; i++ {
				w := args[i]
				w.open = w.open || w.text == "{}"
				run = append(run, w)
			}
			found := h.run(run, "", sh, &where)
			first = worse(first, found)
		}
	}
	return first
}

// fd runs what follows -x or -X on what it finds.
func (h *harmer) fd(args []harmWord, stdin string, sh dialect, where place) (first HarmKind) {
	for i := 0; i < len(args); i++ {
		switch args[i].text {
		case "-x", "-X", "--exec", "--exec-batch":
			var run []harmWord
			for i++; i < len(args) && args[i].text != ";"; i++ {
				run = append(run, args[i])
			}
			found := h.run(append(run, harmWord{text: "{}", open: true}), stdin, sh, &where)
			first = worse(first, found)
		}
	}
	return first
}

// parallel runs its command on each argument or, without one, each argument or
// line of the input is a command.
func (h *harmer) parallel(args []harmWord, stdin string, sh dialect, where place) HarmKind {
	if has(args, "--dry-run", "--dryrun") {
		return ""
	}
	args = options(args, "-j", "-n", "-N", "-a", "-S", "-I", "--jobs", "--arg-file", "--sshlogin")
	end := slices.IndexFunc(args, func(w harmWord) bool { return strings.HasPrefix(w.text, ":::") })
	if end < 0 {
		end = len(args)
	}
	switch run := args[:end]; {
	case len(run) == 1 && strings.ContainsAny(run[0].text, " \t"):
		return h.script(run[0].text, inBash, where)
	case len(run) > 0:
		return h.run(append(slices.Clone(run), harmWord{text: "{}", open: true}), "", sh, &where)
	case end == len(args):
		return h.input(stdin, inBash, where)
	}
	var first HarmKind
	for _, w := range args[end+1:] {
		found := h.script(w.text, inBash, where)
		first = worse(first, found)
	}
	return first
}

// copy is cp, mv, install and ln.
func (h *harmer) copy(name string, args []harmWord, where place) HarmKind {
	var ops []harmWord
	var folder *harmWord
	force := false
	for i := 0; i < len(args); i++ {
		t := args[i].text
		switch {
		case t == "--":
			ops = append(ops, args[i+1:]...)
			i = len(args)
		case t == "--no-clobber":
			return ""
		case t == "--force":
			force = true
		case strings.HasPrefix(t, "--target-directory="):
			folder = &harmWord{strings.TrimPrefix(t, "--target-directory="), args[i].open}
		case t == "--target-directory" || len(t) > 1 && t[0] == '-' && t[1] != '-' && strings.HasSuffix(t, "t"):
			if i+1 < len(args) {
				i++
				folder = &args[i]
			}
		case len(t) > 1 && t[0] == '-':
			if name != "ln" && name != "install" && hasLetterRunWith(t, 'n') {
				return ""
			}
			force = force || hasLetterRunWith(t, 'f')
		default:
			ops = append(ops, args[i])
		}
	}
	if name == "ln" && !force {
		return "" // it fails on what exists
	}
	if folder != nil {
		return h.into(ops, *folder, true, where)
	}
	if len(ops) < 2 {
		// one word that expands may be both, unless install only makes folders
		if len(ops) == 1 && ops[0].open && !(name == "install" && (short(args, 'd') || has(args, "--directory"))) {
			return Overwrites
		}
		return ""
	}
	return h.into(ops[:len(ops)-1], ops[len(ops)-1], false, where)
}

// powershell is the cmdlets that write, and the commands of cmd that copy.
func (h *harmer) powershell(name string, args []harmWord, sh dialect, where place) HarmKind {
	named := map[string]harmWord{}
	var pos []harmWord
	force := false
	for i := 0; i < len(args); i++ {
		t := strings.ToLower(args[i].text)
		if sh == inCmd && strings.HasPrefix(t, "/") && len(t) <= 3 {
			continue
		}
		if len(t) < 2 || t[0] != '-' {
			pos = append(pos, args[i])
			continue
		}
		flag, value, inline := strings.Cut(t[1:], ":")
		if flag == "whatif" {
			return ""
		}
		force = force || strings.HasPrefix("force", flag)
		for _, p := range []string{"path", "literalpath", "filepath", "destination", "value", "filter", "include", "exclude", "encoding", "itemtype", "name"} {
			// a parameter may be written by its start
			if len(flag) < 3 || !strings.HasPrefix(p, flag) {
				continue
			}
			if inline {
				named[p] = harmWord{value, args[i].open}
			} else if i+1 < len(args) {
				i++
				named[p] = args[i]
			}
			break
		}
	}
	// first is the parameter of those names, or the next word without one
	first := func(names ...string) (harmWord, bool) {
		for _, n := range names {
			if w, ok := named[n]; ok {
				return w, true
			}
		}
		if len(pos) == 0 {
			return harmWord{}, false
		}
		w := pos[0]
		pos = pos[1:]
		return w, true
	}
	target, ok := first("path", "literalpath", "filepath")
	if !ok {
		return ""
	}
	switch name {
	case "copy-item", "move-item":
		dest, ok := first("destination")
		if !ok {
			dest = harmWord{text: "."}
		}
		h.write(dest, where)
		if name == "move-item" {
			h.write(target, where)
		}
		return h.into([]harmWord{target}, dest, false, where)
	case "new-item":
		if n, ok := named["name"]; ok {
			target = harmWord{target.text + "/" + n.text, target.open || n.open}
		}
		if !force {
			h.write(target, where)
			return ""
		}
	}
	h.write(target, where)
	return h.anyOver([]harmWord{target}, where)
}

func (h *harmer) shellOfWindows(args []harmWord, stdin string, where place) HarmKind {
	for i := 0; i < len(args); i++ {
		t := strings.ToLower(args[i].text)
		if len(t) < 2 || t[0] != '-' && t[0] != '/' {
			return h.script(joined(args[i:]), inPowerShell, where)
		}
		switch flag := t[1:]; {
		case flag == "c" || strings.HasPrefix("command", flag):
			if rest := args[i+1:]; len(rest) > 0 && rest[0].text != "-" {
				return h.script(joined(rest), inPowerShell, where)
			}
			return h.input(stdin, inPowerShell, where)
		case flag == "f" || flag == "file":
			return ""
		case strings.HasPrefix("encodedcommand", flag) || flag == "ec":
			return Unknown // what it runs cannot be read
		case flag == "ex" || flag == "ep" || flag == "executionpolicy" || flag == "version" || flag == "windowstyle" || flag == "w" || flag == "workingdirectory" || flag == "wd":
			i++
		}
	}
	return h.input(stdin, inPowerShell, where)
}

func (h *harmer) git(args []harmWord, where place) HarmKind {
	var config []harmWord
	for len(args) > 0 && strings.HasPrefix(args[0].text, "-") {
		n := 1
		if args[0].text == "-c" && len(args) > 1 {
			config = append(config, args[1])
		}
		h.risk.Unclear = h.risk.Unclear || len(args) > 1 && args[0].text == "--config-env" && strings.HasPrefix(args[1].text, "alias.")
		switch args[0].text {
		case "-C":
			n = 2
			if len(args) > 1 {
				h.move(args[1:2], &where)
			}
		case "-c", "--git-dir", "--work-tree", "--namespace":
			n = 2
		}
		args = args[min(n, len(args)):]
	}
	wrapped := h.gitRisks(config, args, where)
	return worse(wrapped, h.gitHarm(args, where))
}

// gitHarm is what a git command, after the options of git, destroys.
func (h *harmer) gitHarm(args []harmWord, where place) HarmKind {
	if len(args) == 0 {
		return ""
	}
	rest := args[1:]
	dry := has(rest, "--dry-run") || short(rest, 'n')
	discards := false
	switch args[0].text {
	case "reset":
		discards = has(rest, "--hard", "--merge", "--keep")
	case "clean":
		discards = (has(rest, "--force") || short(rest, 'f')) && !dry
	case "checkout":
		discards = has(rest, "--force", "--patch", ".") || short(rest, 'f') || short(rest, 'p')
		if i := slices.IndexFunc(rest, func(w harmWord) bool { return w.text == "--" }); i >= 0 && i+1 < len(rest) {
			discards = true
		}
		if !has(rest, "-b", "-B", "--orphan") {
			// a name that is a file takes the file back
			discards = discards || slices.ContainsFunc(operands(rest), func(w harmWord) bool {
				paths, _ := h.paths(w, where)
				return slices.ContainsFunc(paths, func(p string) bool {
					found, _ := h.exists(p)
					return found
				})
			})
		}
	case "switch":
		discards = has(rest, "--force", "--discard-changes") || short(rest, 'f')
	case "restore":
		staged := has(rest, "--staged") || short(rest, 'S')
		discards = !staged || has(rest, "--worktree") || short(rest, 'W')
	case "stash":
		discards = len(rest) > 0 && (rest[0].text == "drop" || rest[0].text == "clear")
	case "tag":
		discards = has(rest, "--delete") || short(rest, 'd')
	case "branch":
		discards = short(rest, 'D') || (has(rest, "--delete") || short(rest, 'd')) && (has(rest, "--force") || short(rest, 'f'))
	case "push":
		discards = !dry && (short(rest, 'f') || short(rest, 'd') || slices.ContainsFunc(rest, func(w harmWord) bool {
			t := w.text
			return strings.HasPrefix(t, "--force") || t == "--delete" || t == "--mirror" || t == "--prune" ||
				len(t) > 1 && (t[0] == '+' || t[0] == ':')
		}))
	case "reflog":
		discards = has(rest, "expire", "delete")
	case "gc", "prune":
		discards = has(rest, "--prune=now", "--prune=all", "--expire=now")
	case "filter-branch", "filter-repo":
		discards = true
	case "update-ref":
		discards = has(rest, "-d")
	case "rm":
		if !has(rest, "--cached") && !dry {
			return Deletes
		}
	case "worktree":
		discards = len(rest) > 0 && rest[0].text == "remove"
	case "mv":
		if has(rest, "--force") || short(rest, 'f') {
			return Overwrites
		}
	}
	if discards {
		return Discards
	}
	return ""
}

func (h *harmer) docker(args []harmWord, stdin string, sh dialect, where place) HarmKind {
	args = options(args, "--context", "-H", "--host", "--config", "-l", "--log-level")
	if len(args) == 0 {
		return ""
	}
	rest := args[1:]
	switch args[0].text {
	case "rm", "rmi":
		return Deletes
	case "container", "image", "volume", "network", "builder", "buildx", "system":
		if len(rest) > 0 && slices.Contains([]string{"rm", "remove", "prune"}, rest[0].text) {
			return Deletes
		}
	case "compose":
		return h.compose(rest, stdin, sh, where)
	case "exec", "run":
		return h.inContainer(rest, stdin, sh)
	}
	return ""
}

func (h *harmer) compose(args []harmWord, stdin string, sh dialect, where place) HarmKind {
	args = options(args, "-f", "-p", "--file", "--project-name", "--profile", "--env-file", "--project-directory")
	if len(args) == 0 {
		return ""
	}
	switch rest := args[1:]; args[0].text {
	case "rm":
		return Deletes
	case "down":
		if has(rest, "--volumes") || short(rest, 'v') {
			return Deletes
		}
	case "exec", "run":
		return h.inContainer(rest, stdin, sh)
	}
	return ""
}

// inContainer reads what a container is told to run.
func (h *harmer) inContainer(args []harmWord, stdin string, sh dialect) HarmKind {
	i := slices.IndexFunc(args, func(w harmWord) bool {
		n := commandName(w.text)
		return n == "rm" || n == "find" || n == "git" || n == "redis-cli" || slices.Contains(shells, n)
	})
	if i < 0 {
		return ""
	}
	h.away++
	defer func() { h.away-- }()
	return h.run(args[i:], stdin, sh, &place{lost: true})
}
