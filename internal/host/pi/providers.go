package pi

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// What belongs to one provider is here and nowhere else, and it only applies
// while that provider is the chosen one.

// providersVar carries to the extension the environment of each provider.
const providersVar = "NXY_PROVIDERS"

type providerTraits struct {
	// env is set in Pi while the provider is chosen; home is the folder of nxy.
	env func(home string) map[string]string
	// notice is the key of what is told to the person when the provider is
	// chosen.
	notice string
	// login is the command to run outside to log in; home as above, on the
	// system goos.
	login func(home, goos string) string
	// ways are the ones to sign in, instead of those Pi tells of.
	ways []chat.LoginWay
	// program signs in instead of Pi, with the arguments signIn and, for a way,
	// the environment of wayEnv. With status it says by its exit code, 0 or
	// not, whether someone is signed in. install is the key of how to install it.
	program        string
	signIn, status []string
	wayEnv         map[chat.LoginWay]map[string]string
	install        string
}

var providers = map[string]providerTraits{
	// Claude through the bridge: its own configuration folder keeps the hooks
	// and plugins of Claude Code out of the conversation.
	"claude-bridge": {
		env: func(home string) map[string]string {
			return map[string]string{"CLAUDE_CONFIG_DIR": bridgeDir(home)}
		},
		notice: "pi.bridge.notice",
		ways:   []chat.LoginWay{chat.LoginBrowser, chat.LoginNoBrowser}, // only an account
		login: func(home, goos string) string {
			return withVariable(goos, "CLAUDE_CONFIG_DIR", bridgeDir(home), "claude auth login")
		},
		program: "claude",
		signIn:  []string{"auth", "login"},
		status:  []string{"auth", "status"},
		// claude auth login has no option for it: with a browser that does
		// nothing it leaves the address to be opened by hand
		wayEnv:  map[chat.LoginWay]map[string]string{chat.LoginNoBrowser: {"BROWSER": "true"}},
		install: "pi.fix.no_claude",
	},
}

func bridgeDir(home string) string { return filepath.Join(home, "pi", "claude") }

// loginWays are the ways to sign in to the provider name, which Pi says takes an
// account, a key or both; the account and the browser go first.
func loginWays(name string, account, key bool) []chat.LoginWay {
	if ways := providers[name].ways; ways != nil {
		return slices.Clone(ways)
	}
	var out []chat.LoginWay
	if account {
		out = append(out, chat.LoginBrowser, chat.LoginNoBrowser)
	}
	if key {
		out = append(out, chat.LoginKey)
	}
	return out
}

// providerOf is the provider of a model written as provider/id.
func providerOf(model string) string {
	provider, _, _ := strings.Cut(model, "/")
	return provider
}

// noticed says if the notice of a provider is among those a conversation has, in
// whatever language it was said.
func noticed(notices []string, key string) bool {
	return slices.ContainsFunc(words.Every(key), func(text string) bool { return slices.Contains(notices, text) })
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

// withLogin adds to the error of a login how to log in to the provider of model,
// on the system goos, unless it already says how in the language of w.
func withLogin(w *words.Words, text, model, home, goos string) string {
	start := w.Say("pi.login.head")
	if strings.Contains(text, start) {
		return text
	}
	name := providerOf(model)
	head, command := start+" "+w.Say("pi.login.or_key")+":", "pi auth login "+cmp.Or(name, w.Say("pi.login.provider"))
	if p := providers[name]; p.login != nil {
		head, command = start+":", p.login(home, goos)
	}
	hint := head + "\n" + chat.Command + command
	if text == "" {
		return hint
	}
	return text + "\n" + hint
}
