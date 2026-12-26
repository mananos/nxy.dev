package pi

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// What belongs to one provider is here and nowhere else, and it only applies
// while that provider is the chosen one.

// providersVar carries to the extension the environment of each provider.
const providersVar = "NXY_PROVIDERS"

type providerTraits struct {
	// name is how it is shown, instead of the name Pi tells.
	name string
	// env is set in Pi while the provider is chosen; home is the folder of nxy.
	env func(home string) map[string]string
	// ways are the ones to sign in, instead of those Pi tells of.
	ways []chat.LoginWay
	// program signs in instead of Pi, with the arguments signIn. With status it
	// says by its exit code, 0 or not, whether someone is signed in. install is
	// the key of how to install it.
	program        string
	signIn, status []string
	install        string
	// addon is the package without which Pi does not have the provider.
	addon *Addon
	// limit reads what the provider says of its limits of use, in a notification
	// or in a failure.
	limit func(text string) (limitNote, bool)
}

// limitKind is what a provider says of a limit, the weightiest first.
type limitKind int

const (
	limitWarning limitKind = iota + 1 // part of it is used
	limitReached
	limitExtra   // it was reached, and what follows is paid apart
	limitBilled  // paid apart without a limit reached: the model may need credits
	limitUnknown // a failure of use that tells nothing else
)

// limitNote is a limit as the provider told it; what it did not say is empty.
type limitNote struct {
	kind    limitKind
	window  string
	percent int
	resets  string // the time, as it was written
}

// The texts of the bridge of Claude. They are only read, never shown.
var (
	bridgeWarning = regexp.MustCompile(`^Claude rate limit warning: (\d+)% used \((\w*)\)`)
	bridgeReached = regexp.MustCompile(`^Claude subscription rate limit reached \((\w+)\) — resets at (.+)$`)
	bridgeExtra   = regexp.MustCompile(`^Claude subscription rate limit reached \((\w+)\) — requests are now billed to Extra Usage`)
	bridgeBilled  = regexp.MustCompile(`^Claude Code request billed to Extra Usage:`)
	bridgeFailed  = regexp.MustCompile(`Claude quota exceeded — rate limit(?: \((\w+)\))?(?: — resets (.*?))?: `)
)

func bridgeLimit(text string) (limitNote, bool) {
	// time is the one the bridge writes, which says "unknown" without one
	time := func(s string) string {
		if s == "unknown" {
			return ""
		}
		return s
	}
	if m := bridgeWarning.FindStringSubmatch(text); m != nil {
		percent, _ := strconv.Atoi(m[1])
		return limitNote{kind: limitWarning, window: m[2], percent: percent}, true
	}
	if m := bridgeReached.FindStringSubmatch(text); m != nil {
		return limitNote{kind: limitReached, window: m[1], resets: time(m[2])}, true
	}
	if m := bridgeExtra.FindStringSubmatch(text); m != nil {
		return limitNote{kind: limitExtra, window: m[1]}, true
	}
	if bridgeBilled.MatchString(text) {
		return limitNote{kind: limitBilled}, true
	}
	if m := bridgeFailed.FindStringSubmatch(text); m != nil {
		return limitNote{kind: limitReached, window: m[1], resets: time(m[2])}, true
	}
	return limitNote{}, false
}

// Addon is a package of npm a provider needs, which Pi loads as an extension.
type Addon struct {
	Program       string // its folder among the copies of nxy
	Name, Version string // in the registry; the version is exact
	Entry         string // the file of the package Pi loads
	Size          int    // MB on disk, to tell before installing
	ByHand        string // the command that puts it in the Pi of the person
	Notice        string // the key of what to know before installing it
	// binaries are where the copy of program the package brings may be, from its
	// node_modules, the likeliest first.
	binaries func(goos, goarch string, musl bool) []string
}

// ProviderName is how the provider is shown; its id if it has no name of ours.
func ProviderName(provider string) string {
	return cmp.Or(providers[provider].name, provider)
}

// AddonOf is the package the provider needs, if it needs one.
func AddonOf(provider string) (Addon, bool) {
	if a := providers[provider].addon; a != nil {
		return *a, true
	}
	return Addon{}, false
}

// Bridge is the provider of Claude, which needs a bridge installed.
const Bridge = "claude-bridge"

const bridgeVersion = "0.13.4"

// bridge is what Pi needs to reach Claude; it brings its own copy of claude.
var bridge = Addon{
	Program:  "claude-bridge",
	Name:     "pi-claude-bridge",
	Version:  bridgeVersion,
	Entry:    "src/index.ts",
	Size:     360,
	ByHand:   "pi install npm:pi-claude-bridge@" + bridgeVersion,
	Notice:   "pi.bridge.notice",
	binaries: claudeBinaries,
}

// claudeBinaries is where the SDK of the bridge has claude: one package for each
// system, and on Linux one for each C library, of which npm installs the one
// that serves.
func claudeBinaries(goos, goarch string, musl bool) []string {
	system, file := goos, "claude"
	if goos == "windows" {
		system, file = "win32", "claude.exe"
	}
	if goarch == "amd64" {
		goarch = "x64"
	}
	name := "@anthropic-ai/claude-agent-sdk-" + system + "-" + goarch
	switch {
	case goos != "linux":
		return []string{name + "/" + file}
	case musl:
		return []string{name + "-musl/" + file, name + "/" + file}
	}
	return []string{name + "/" + file, name + "-musl/" + file}
}

var providers = map[string]providerTraits{
	// Claude through the bridge: its own configuration folder keeps the hooks
	// and plugins of Claude Code out of the conversation.
	"claude-bridge": {
		name: "Claude",
		env: func(home string) map[string]string {
			return map[string]string{"CLAUDE_CONFIG_DIR": bridgeDir(home)}
		},
		// only an account, and claude auth login has no option to not open the
		// browser
		ways:    []chat.LoginWay{chat.LoginBrowser},
		program: "claude",
		signIn:  []string{"auth", "login"},
		status:  []string{"auth", "status"},
		install: "pi.fix.no_claude",
		addon:   &bridge,
		limit:   bridgeLimit,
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

// Bridged says if one of the models goes through the bridge of Claude.
func Bridged(models []chat.ModelInfo) bool {
	return slices.ContainsFunc(models, func(m chat.ModelInfo) bool { return m.Provider == "claude-bridge" })
}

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

// withLogin adds to the error of a login the /login of the provider of model,
// unless it already says it in the language of w.
func withLogin(w *words.Words, text, model string) string {
	hint := w.Say("pi.login.head")
	if strings.Contains(text, hint) {
		return text
	}
	if name := providerOf(model); name != "" {
		hint += " " + name
	}
	if text == "" {
		return hint
	}
	return text + "\n" + hint
}
