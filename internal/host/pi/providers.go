package pi

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// What belongs to one provider is here and nowhere else, and it only applies
// while that provider is the chosen one.

// providersVar carries to the extension the environment of each provider.
const providersVar = "NXY_PROVIDERS"

type providerTraits struct {
	// env is set in Pi while the provider is chosen; home is the folder of nxy.
	env func(home string) map[string]string
	// notice is told to the person when the provider is chosen.
	notice string
	// login is the command to run outside to log in; home as above, on the
	// system goos.
	login func(home, goos string) string
}

var providers = map[string]providerTraits{
	// Claude through the bridge: its own configuration folder keeps the hooks
	// and plugins of Claude Code out of the conversation.
	"claude-bridge": {
		env: func(home string) map[string]string {
			return map[string]string{"CLAUDE_CONFIG_DIR": bridgeDir(home)}
		},
		notice: "Con una suscripción de Claude, este puente es sólo para uso propio; para otras personas hace falta una API key.",
		login: func(home, goos string) string {
			return withVariable(goos, "CLAUDE_CONFIG_DIR", bridgeDir(home), "claude auth login")
		},
	},
}

func bridgeDir(home string) string { return filepath.Join(home, "pi", "claude") }

// providerOf is the provider of a model written as provider/id.
func providerOf(model string) string {
	provider, _, _ := strings.Cut(model, "/")
	return provider
}

// providerEnv is the value of providersVar.
func providerEnv(home string) string {
	out := map[string]map[string]string{}
	for name, p := range providers {
		if p.env != nil {
			out[name] = p.env(home)
		}
	}
	b, _ := json.Marshal(out) // only strings: it cannot fail
	return string(b)
}

// withVariable is command run with a variable that is not left set, as the
// shells of the system goos take it.
func withVariable(goos, name, value, command string) string {
	if goos == "windows" { // the same in PowerShell and in cmd
		value = strings.NewReplacer("^", "^^", "&", "^&", "|", "^|", "<", "^<", ">", "^>").Replace(value)
		return `cmd /c "set ` + name + "=" + value + "&& " + command + `"`
	}
	return name + "='" + strings.ReplaceAll(value, "'", `'\''`) + "' " + command
}

// loginHead starts what is said of how to log in.
const loginHead = "Para entrar, corré afuera"

// withLogin adds to the error of a login how to log in to the provider of model,
// on the system goos, unless it already says how.
func withLogin(text, model, home, goos string) string {
	if strings.Contains(text, loginHead) {
		return text
	}
	name := providerOf(model)
	head, command := loginHead+" (o poné su clave en el entorno):", "pi auth login "+cmp.Or(name, "<proveedor>")
	if p := providers[name]; p.login != nil {
		head, command = loginHead+":", p.login(home, goos)
	}
	hint := head + "\n" + chat.Command + command
	if text == "" {
		return hint
	}
	return text + "\n" + hint
}
