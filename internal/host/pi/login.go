package pi

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	providersCommand = "nxy-providers" // the extension registers it
	// providersStatus is the reserved key of the status the command answers with.
	providersStatus = "nxy:providers"
)

// ErrNoProgram is why LoginProgram fails when the program of a provider is not
// there.
var ErrNoProgram = words.NewFault("pi.no_program")

// controlTimeout is how long the program of a provider has to say whether
// someone is signed in; the tests change it.
var controlTimeout = 5 * time.Second

// piFlags is what each way adds to the login of Pi.
var piFlags = map[chat.LoginWay]string{chat.LoginNoBrowser: "--no-browser", chat.LoginKey: "--api-key"}

// LoginProgram is what to run, with the terminal for itself, to sign in to
// provider in that way. It runs in the folder of nxy, not in the one of the
// project.
func LoginProgram(provider string, way chat.LoginWay) (platform.TreeSpec, error) {
	var none platform.TreeSpec
	// an id that starts as an option would be taken as one
	if provider == "" || strings.HasPrefix(provider, "-") {
		return none, words.NewFault("pi.login.bad_provider", "provider", provider)
	}
	if !slices.Contains(loginWays(provider, true, true), way) {
		return none, words.NewFault("pi.login.bad_way")
	}
	home, err := nxyDir()
	if err != nil {
		return none, err
	}
	p := providers[provider]
	spec := platform.TreeSpec{Dir: home, Env: []string{noCurrentDir}}
	if p.program == "" {
		install, err := Locate()
		if err != nil {
			return none, notInstalled(err)
		}
		spec.Argv = append(install.Argv(), "auth", "login", provider)
		if flag := piFlags[way]; flag != "" {
			spec.Argv = append(spec.Argv, flag)
		}
		return spec, nil
	}
	path, err := programPath(p)
	if err != nil {
		missing := words.NewFault("pi.program.not_found", "program", p.program).Because(err)
		return none, fmt.Errorf("%w: %w\n%w", ErrNoProgram, missing, words.NewFault(p.install))
	}
	spec.Argv = append([]string{path}, p.signIn...)
	spec.Env = append(spec.Env, programEnv(p, home)...)
	return spec, nil
}

// nxyDir is the folder of nxy, made if it was not there.
func nxyDir() (string, error) {
	home, err := platform.UserDir()
	if err != nil {
		return "", err
	}
	if home, err = filepath.Abs(home); err != nil {
		return "", err
	}
	return home, os.MkdirAll(home, 0o755)
}

// programEnv is the environment the program of a provider always has.
func programEnv(p providerTraits, home string) []string {
	var out []string
	if p.env != nil {
		for name, value := range p.env(home) {
			out = append(out, name+"="+value)
		}
	}
	return out
}

// programPath is the program of a provider: the copy its package brings, or else
// the one of PATH.
func programPath(p providerTraits) (string, error) {
	if p.addon != nil {
		if path := bundled(*p.addon); path != "" {
			return path, nil
		}
	}
	return lookPath(p.program)
}

// statusProgram is how the program of a provider is asked whether someone is
// signed in; false if it has no such control or the program is not there.
func statusProgram(provider, home string) (platform.TreeSpec, bool) {
	p := providers[provider]
	if p.status == nil {
		return platform.TreeSpec{}, false
	}
	path, err := programPath(p)
	if err != nil {
		return platform.TreeSpec{}, false
	}
	return platform.TreeSpec{
		Dir:  home,
		Argv: append([]string{path}, p.status...),
		Env:  append(programEnv(p, home), noCurrentDir),
	}, true
}

// signedIn runs a statusProgram. Only its exit code is taken; known is false
// when it did not get to give one.
func signedIn(ctx context.Context, spec platform.TreeSpec, timeout time.Duration) (ready, known bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r, err := platform.RunTree(ctx, spec)
	return r.Exit == 0, err == nil && r.Exit >= 0
}

// signInCheck is a control under way; the answer is there once done is closed.
type signInCheck struct {
	done         chan struct{}
	ready, known bool
}

// startControls asks every provider with a control of its own, along with Pi.
func (s *Session) startControls(home string) {
	ctx, stop := context.WithCancel(s.closed)
	s.stopControls, s.atOpen = stop, map[string]*signInCheck{}
	for name := range providers {
		spec, ok := statusProgram(name, home)
		if !ok {
			continue
		}
		check, timeout := &signInCheck{done: make(chan struct{})}, controlTimeout
		s.atOpen[name] = check
		s.controls.Add(1)
		go func() {
			defer s.controls.Done()
			defer close(check.done)
			check.ready, check.known = signedIn(ctx, spec, timeout)
		}()
	}
}

// signedOut says if every model is of a provider whose own control says that
// nobody is signed in. With any other one, the controls are not waited for.
func (s *Session) signedOut(models []chat.ModelInfo) bool {
	for _, m := range models {
		if providers[m.Provider].status == nil {
			s.stopControls()
			return false
		}
	}
	asked := map[string]bool{}
	for _, m := range models {
		if asked[m.Provider] {
			continue
		}
		asked[m.Provider] = true
		if ready, known := s.control(m.Provider); !known || ready {
			return false
		}
	}
	return true
}

// control is what the control of a provider says: the one started by Open, or,
// without CheckLogin, one run now.
func (s *Session) control(provider string) (ready, known bool) {
	if s.atOpen != nil {
		check := s.atOpen[provider]
		if check == nil {
			return false, false // its program is not there
		}
		<-check.done
		return check.ready, check.known
	}
	home, err := nxyDir()
	if err != nil {
		return false, false
	}
	spec, ok := statusProgram(provider, home)
	if !ok {
		return false, false
	}
	return signedIn(s.closed, spec, controlTimeout)
}

// Providers lists the providers that can be signed in to. With the id of one in
// refresh, the running Pi reads it again first, and Models then has what it
// offers. Two asked at once are read one after the other.
func (s *Session) Providers(refresh string) ([]chat.Provider, error) {
	s.reading.Lock()
	defer s.reading.Unlock()
	message := "/" + providersCommand
	if refresh != "" {
		message += " " + refresh
	}
	r, err := s.call(command{Type: "prompt", Message: message})
	if err != nil {
		return nil, err
	}
	var told []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Ready   bool   `json:"ready"`
		Account bool   `json:"account"`
		Key     bool   `json:"key"`
	}
	if json.Unmarshal([]byte(r.providers), &told) != nil {
		return nil, words.NewFault("pi.no_providers")
	}
	home, err := nxyDir()
	if err != nil {
		return nil, err
	}
	var out []chat.Provider
	for _, p := range told {
		ways := loginWays(p.ID, p.Account, p.Key)
		if len(ways) == 0 {
			continue
		}
		// what Pi says stays when the control cannot tell
		if spec, ok := statusProgram(p.ID, home); ok {
			if ready, known := signedIn(s.closed, spec, controlTimeout); known {
				p.Ready = ready
			}
		}
		name := cmp.Or(providers[p.ID].name, p.Name)
		out = append(out, chat.Provider{ID: p.ID, Name: name, Ready: p.Ready, Ways: ways})
	}
	// Pi does not tell of those whose package is not there
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		p := providers[id]
		if p.addon == nil || addonModules(*p.addon) != "" ||
			slices.ContainsFunc(out, func(told chat.Provider) bool { return told.ID == id }) {
			continue
		}
		out = append(out, chat.Provider{ID: id, Name: cmp.Or(p.name, id), Ways: loginWays(id, true, true), Install: true})
	}
	return out, nil
}
