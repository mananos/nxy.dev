package shell

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// commandName is what the first word of a command looks like: a path is not one.
var commandName = regexp.MustCompile(`^/[\p{L}\p{N}_.:-]+$`)

// command splits a message that is a command in its name and its argument.
func command(text string) (name, arg string, ok bool) {
	first, rest := text, ""
	if i := strings.IndexFunc(text, unicode.IsSpace); i >= 0 {
		first, rest = text[:i], strings.TrimSpace(text[i:])
	}
	if !commandName.MatchString(first) {
		return "", "", false
	}
	return first[1:], rest, true
}

// own are the commands of the shell.
var own = map[string]func(*shell, string){
	"modelo":   (*shell).models,
	"effort":   (*shell).efforts,
	"ayuda":    (*shell).help,
	"sesiones": (*shell).sessions,
	"titulo":   (*shell).title,
	"salir":    (*shell).quit,
}

// submit takes a message of the box: a command of the shell runs at once, and
// the rest waits its turn to be sent.
func (s *shell) submit(text string) {
	s.hint = ""
	if name, arg, ok := command(text); ok && own[name] != nil && !strings.Contains(text, "\n") {
		if s.switching && name != "salir" {
			s.box.Restore([]string{text})
			s.hint = "Abriendo la charla…"
			return
		}
		own[name](s, arg)
		return
	}
	s.waiting = append(s.waiting, text)
	s.dispatch()
}

// unsure reports whether a message is a command that is not of the shell: it is
// only sent if the engine offers it.
func unsure(text string) (string, bool) {
	name, _, ok := command(text)
	return name, ok && own[name] == nil
}

// offered are the commands the engine has, asked for before sending one.
type offered struct {
	names []string
	err   error
}

// checked sends the command on its way if the engine offers it, and gives it
// back to the box if nobody knows it.
func (s *shell) checked(o offered) {
	m := s.sending
	name, _ := unsure(m.text)
	switch {
	case m.stopped:
		s.delivered(errors.New("frenado"))
	case o.err != nil:
		s.delivered(o.err)
	case slices.Contains(o.names, name):
		engine := s.Chat
		go func() { s.sent <- engine.Send(m.text) }()
	default:
		s.sending = nil
		s.hint = "No conozco /" + name + ". /ayuda muestra los comandos."
		s.restore(m.text)
	}
}

// restore puts back in the box what was not sent, with what waited behind it,
// and reports whether there was any.
func (s *shell) restore(first ...string) bool {
	all := append(first, s.waiting...)
	s.box.Restore(all)
	s.waiting = nil
	return len(all) > 0
}

var helpText = []string{
	"Teclas",
	"  Enter envía",
	"  Ctrl+J, Alt+Enter, o una \\ al final y Enter: otra línea",
	"  Esc frena lo que está haciendo, o cierra una lista",
	"  Ctrl+C dos veces sale",
	"  ↑↓ mueven el cursor y recorren lo ya enviado",
	"Comandos",
	"  /modelo [proveedor/modelo]  elige el modelo",
	"  /effort [nivel]  elige cuánto razona",
	"  /sesiones  elige otra charla de esta carpeta",
	"  /titulo nombre  le pone nombre a la charla",
	"  /salir  sale",
	"  /ayuda  esta explicación",
	"  Los demás comandos del motor se mandan como mensaje",
	"Al abrir: nxy shell [--model proveedor/modelo] [--effort nivel] [--no-ask]",
	"  --continue sigue la última charla de la carpeta, --resume [id] la elige",
}

func (s *shell) help(string) {
	p := &picker{title: "Ayuda", info: true}
	for _, l := range helpText {
		p.options = append(p.options, option{entry: render.MenuEntry{Text: l}})
	}
	s.menu = p
}
