// Package probe checks that the executables an Accept command uses exist in
// the shell that will run it, so a missing tool is reported before running.
package probe

import (
	"context"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// Miss is a command that is not available; Alt is a known variant that is.
type Miss = domain.Miss

// variant describes a command with a known equivalent form.
type variant struct {
	cmd      string // what the Accept uses
	probe    string // command that exits 0 when cmd works (plugins)
	needs    string // executable that must exist for probe (plugins)
	alt      string // known equivalent
	altProbe string // command that exits 0 when alt works
}

var variants = []variant{
	{cmd: "docker compose", probe: "docker compose version", needs: "docker", alt: "docker-compose", altProbe: "docker-compose version"},
	{cmd: "docker-compose", probe: "docker-compose version", alt: "docker compose", altProbe: "docker compose version"},
}

var (
	assignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	wordRe   = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)
	keywords = map[string]bool{"if": true, "then": true, "else": true, "elif": true, "fi": true, "for": true, "while": true,
		"until": true, "do": true, "done": true, "case": true, "esac": true, "in": true, "function": true, "time": true}
	cmdBuiltins = map[string]bool{"echo": true, "dir": true, "type": true, "set": true, "cd": true, "copy": true, "del": true,
		"md": true, "mkdir": true, "rd": true, "rmdir": true, "move": true, "ren": true, "rename": true, "cls": true,
		"exit": true, "if": true, "for": true, "call": true, "start": true, "title": true, "ver": true, "pushd": true,
		"popd": true, "path": true, "pause": true, "rem": true, "setlocal": true, "endlocal": true, "assoc": true,
		"mklink": true, "date": true, "time": true, "vol": true, "color": true, "erase": true}
)

// segments splits s at &&, ||, ;, | and newlines outside quotes.
func segments(s string) []string {
	var out []string
	var cur strings.Builder
	var q byte
	flush := func() { out = append(out, cur.String()); cur.Reset() }
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
			cur.WriteByte(c)
		case c == '\'' || c == '"':
			q = c
			cur.WriteByte(c)
		case c == '\\' && i+1 < len(s) && s[i+1] == '\n':
			i++
		case c == '\\' && i+2 < len(s) && s[i+1] == '\r' && s[i+2] == '\n':
			i += 2
		case c == ';' || c == '|' || c == '\n' || c == '&' && i+1 < len(s) && s[i+1] == '&':
			if c == '|' && i+1 < len(s) && s[i+1] == '|' || c == '&' {
				i++
			}
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}

// Commands returns the executables (deduplicated, in order) the accept runs:
// the first token of each segment, skipping VAR=x, cd and paths. A segment
// whose first token cannot be extracted safely is not probed.
func Commands(accept string) []string {
	var out []string
	seen := map[string]bool{}
	for _, seg := range segments(accept) {
		if strings.Contains(seg, "$(") || strings.Contains(seg, "`") || strings.Contains(seg, "(") {
			continue
		}
		f := strings.Fields(seg)
		for len(f) > 0 && assignRe.MatchString(f[0]) {
			f = f[1:]
		}
		if len(f) == 0 {
			continue
		}
		w := f[0]
		if w == "cd" || keywords[w] || !wordRe.MatchString(w) {
			continue
		}
		if w == "docker" && len(f) > 1 && f[1] == "compose" {
			w = "docker compose"
		}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func findVariant(cmd string) (variant, bool) {
	for _, v := range variants {
		if v.cmd == cmd {
			return v, true
		}
	}
	return variant{}, false
}

// Script builds the probe for kind ("sh" or "cmd"). It prints one
// "MISS:<cmd>:<alt>" line per missing command.
func Script(kind string, cmds []string) string {
	var lines []string
	for _, c := range cmds {
		v, plugin := findVariant(c)
		if kind == "cmd" {
			const n = ` >nul 2>nul`
			miss := func(name string) string {
				if plugin {
					return v.altProbe + n + " && echo MISS:" + name + ":" + v.alt + " || echo MISS:" + name + ":"
				}
				return "echo MISS:" + name + ":"
			}
			if plugin && v.needs != "" {
				lines = append(lines, "where "+v.needs+n+" && ("+v.probe+n+" || ("+miss(c)+")) || ("+miss(v.needs)+")")
			} else if plugin {
				lines = append(lines, "where "+c+n+" || ("+miss(c)+")")
			} else if !cmdBuiltins[strings.ToLower(c)] {
				lines = append(lines, "where "+c+" >nul 2>nul || echo MISS:"+c+":")
			}
			continue
		}
		const q = ` >/dev/null 2>&1`
		switch {
		case plugin && v.needs != "":
			lines = append(lines, "if command -v "+v.needs+q+"; then "+v.probe+q+" || { if "+v.altProbe+q+"; then echo 'MISS:"+c+":"+v.alt+"'; else echo 'MISS:"+c+":'; fi; }; else if "+v.altProbe+q+"; then echo 'MISS:"+v.needs+":"+v.alt+"'; else echo 'MISS:"+v.needs+":'; fi; fi")
		case plugin:
			lines = append(lines, "command -v "+c+q+" || { if "+v.altProbe+q+"; then echo 'MISS:"+c+":"+v.alt+"'; else echo 'MISS:"+c+":'; fi; }")
		default:
			lines = append(lines, "command -v "+c+q+" || echo 'MISS:"+c+":'")
		}
	}
	if kind == "cmd" {
		return strings.Join(lines, " & ")
	}
	return strings.Join(lines, "\n")
}

func parse(out string) []Miss {
	var ms []Miss
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "MISS:") {
			continue
		}
		p := strings.SplitN(l[len("MISS:"):], ":", 2)
		m := Miss{Cmd: strings.TrimSpace(p[0])}
		if len(p) > 1 {
			m.Alt = strings.TrimSpace(p[1])
		}
		ms = append(ms, m)
	}
	return ms
}

type runner func(ctx context.Context, dir, cmd string) (int, string, error)

func check(ctx context.Context, dir, kind string, accepts []string, run runner) ([]Miss, error) {
	var cmds []string
	seen := map[string]bool{}
	for _, a := range accepts {
		for _, c := range Commands(a) {
			if !seen[c] {
				seen[c] = true
				cmds = append(cmds, c)
			}
		}
	}
	script := Script(kind, cmds)
	if script == "" {
		return nil, nil
	}
	_, out, err := run(ctx, dir, script)
	if err != nil {
		return nil, err
	}
	return parse(out), nil
}

// Check probes the commands of accepts in the shell that runs an Accept and
// returns the ones that are missing.
func Check(ctx context.Context, dir string, accepts []string) ([]Miss, error) {
	kind := platform.ShellKind(runtime.GOOS, exec.LookPath)
	return check(ctx, dir, kind, accepts, func(ctx context.Context, dir, cmd string) (int, string, error) {
		return platform.RunShell(ctx, dir, cmd, 64*1024)
	})
}
