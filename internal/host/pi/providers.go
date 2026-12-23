package pi

import (
	"encoding/json"
	"path/filepath"
	"strings"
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
	// login says what to run outside to log in; home as above.
	login func(home string) string
}

var providers = map[string]providerTraits{
	// Claude through the bridge: its own configuration folder keeps the hooks
	// and plugins of Claude Code out of the conversation.
	"claude-bridge": {
		env: func(home string) map[string]string {
			return map[string]string{"CLAUDE_CONFIG_DIR": bridgeDir(home)}
		},
		notice: "Con una suscripción de Claude, este puente es sólo para uso propio; para otras personas hace falta una API key.",
		login: func(home string) string {
			return "claude auth login, con la variable CLAUDE_CONFIG_DIR puesta en " + bridgeDir(home)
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

// withLogin adds to the error of a login how to log in to the provider of model.
func withLogin(text, model, home string) string {
	name := providerOf(model)
	var how string
	switch p := providers[name]; {
	case p.login != nil:
		how = p.login(home)
	case name == "":
		how = "pi auth login <proveedor>, o poné su clave en el entorno"
	default:
		how = "pi auth login " + name + ", o poné su clave en el entorno"
	}
	hint := "Para entrar, corré afuera: " + how
	switch {
	case strings.Contains(text, hint):
		return text
	case text == "":
		return hint
	}
	return text + ". " + hint
}
