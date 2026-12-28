package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/mananos/nxy.dev/v2/internal/app/shell"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/kit"
	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// shellKit is what installs into the tools of nxy; the tests swap it.
var shellKit = kit.FromEnv

// firstNode is the oldest Node the tested Pi runs with, to judge one when there
// is no Pi to ask.
const firstNode = "22.19.0"

// The sizes told before downloading, in MB.
const nodeSize, piSize = 50, 150

// shellNeeds is what nxy would install of what was found. Its Pi is installed
// with the npm of its Node, which is fetched for that too. web is the search of
// the web, installed along with Pi, and optional.
type shellNeeds struct{ node, pi, web bool }

func (n shellNeeds) any() bool { return n.node || n.pi }

// needsOf is nothing when the Pi that NXY_PI names does not serve: it is never
// replaced.
func needsOf(found pi.Found, k kit.Kit) shellNeeds {
	if found.Pi.Err != nil && os.Getenv("NXY_PI") != "" {
		return shellNeeds{}
	}
	n := shellNeeds{node: found.Node.Err != nil, pi: found.Pi.Err != nil}
	if n.pi {
		if _, err := os.Stat(k.NodeExe()); err != nil {
			n.node = true
		}
		n.web = lacksWeb()
	}
	return n
}

func lacksWeb() bool {
	installed, _, _ := pi.WebState()
	return !installed
}

// readyPi finds Node and Pi. What is missing is offered to be installed to a
// person who can be asked.
func readyPi(stdin io.Reader, stdout io.Writer, said *words.Words, asks bool) (pi.Install, error) {
	install, err := pi.Locate()
	if err == nil {
		return install, nil
	}
	found, missing := pi.Missing()
	if missing == nil {
		return pi.Locate()
	}
	k, err := shellTools()
	if err != nil {
		return pi.Install{}, err
	}
	need := needsOf(found, k)
	switch {
	case !need.any():
		return pi.Install{}, missing
	case !asks:
		return pi.Install{}, errors.Join(missing, words.NewFault("shell.first.no_terminal"))
	}
	showFound(stdout, said, found)
	if err := offerInstall(stdin, stdout, said, k, found, need); err != nil {
		return pi.Install{}, err
	}
	if _, missing = pi.Missing(); missing != nil {
		return pi.Install{}, missing
	}
	return pi.Locate()
}

func shellTools() (kit.Kit, error) {
	dir, err := pi.ToolsDir()
	if err != nil {
		return kit.Kit{}, err
	}
	return shellKit(dir), nil
}

// oldNode says if the node found is too old for the Pi to be installed.
func oldNode(found pi.Found) bool {
	n := found.Node
	return n.Version != "" && (n.Err != nil || found.Pi.Err != nil && !n.Own && version.Compare(n.Version, firstNode) < 0)
}

// showFound says what is there of Node and Pi.
func showFound(stdout io.Writer, said *words.Words, found pi.Found) {
	for _, line := range foundLines(said, found) {
		fmt.Fprintln(stdout, line)
	}
}

func foundLines(said *words.Words, found pi.Found) (out []string) {
	line := func(program string, p pi.Part, old bool) {
		switch {
		case old:
			out = append(out, said.Say("shell.first.old", "program", program, "version", p.Version))
		case p.Err != nil:
			out = append(out, said.Say("shell.first.lacks", "program", program))
		default:
			out = append(out, said.Say("shell.first.have", "program", program, "version", p.Version))
		}
	}
	line("Node", found.Node, oldNode(found))
	line("Pi", found.Pi, found.Pi.Err != nil && found.Pi.Version != "")
	return out
}

// offerInstall shows what would be installed, from where and into which folder,
// and installs it with a yes. With anything else it says how to do it by hand.
func offerInstall(stdin io.Reader, stdout io.Writer, said *words.Words, k kit.Kit, found pi.Found, need shellNeeds) error {
	ask := firstQuestion(foundLines(said, found))
	ask.detail = []string{said.Say("shell.first.plan")}
	item := func(program, v string, size int, from string) {
		folder := k.Folder(strings.ToLower(program), v)
		ask.detail = append(ask.detail, said.Say("shell.first.item", "program", program, "version", v, "size", size, "from", from, "folder", folder))
	}
	if need.node {
		item("Node", kit.NodeVersion, nodeSize, k.Origin())
	}
	if need.pi {
		item("Pi", pi.TestedVersion, piSize, kit.Registry)
	}
	if need.web {
		a := pi.Web
		ask.detail = append(ask.detail,
			said.Say("shell.first.item", "program", a.Name, "version", a.Version, "size", a.Size, "from", kit.Registry, "folder", k.Folder(a.Program, a.Version)),
			said.Say("shell.web.plan"))
	}
	yes, err := chooseYes(stdin, stdout, said, ask)
	if err != nil {
		return err
	}
	if !yes {
		// refused with a Pi that serves, the search counts as offered
		if need.web && found.Pi.Err == nil {
			_ = webAnswers().MarkOffered()
		}
		// with nothing missing it was an update
		if found.Node.Err != nil || found.Pi.Err != nil || oldNode(found) {
			byHand(stdout, said, found)
		}
		return errSaid
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	err = installNeeds(ctx, stdout, said, k, need)
	switch {
	case ctx.Err() != nil:
		return words.NewFault("shell.first.cancelled")
	case err != nil:
		return errors.Join(err, words.NewFault("shell.first.retry"))
	}
	return nil
}

// firstQuestion asks to install, under what was already shown.
func firstQuestion(shown []string) yesNo {
	return yesNo{
		question: "shell.first.question", written: "shell.first.question_written",
		yes: "shell.first.yes", no: "shell.first.no", shown: shown,
	}
}

// installNeeds installs Node first, then Pi and last the search of the web,
// whose failure is told and nothing else.
func installNeeds(ctx context.Context, stdout io.Writer, said *words.Words, k kit.Kit, need shellNeeds) error {
	if need.node {
		fmt.Fprintln(stdout, said.Say("shell.first.downloading", "version", kit.NodeVersion))
		if _, err := k.Node(ctx); err != nil {
			return err
		}
	}
	if need.pi {
		fmt.Fprintln(stdout, said.Say("shell.first.installing", "version", pi.TestedVersion))
		p := kit.Package{Program: "pi", Name: pi.Package, Version: pi.TestedVersion, Entry: pi.Entry, Starts: true}
		if _, err := k.Install(ctx, p); err != nil {
			return err
		}
	}
	if need.web {
		// asked under the yes of Pi: failing, it is not offered again
		_ = webAnswers().MarkOffered()
		fmt.Fprintln(stdout, said.Say("shell.web.installing", "version", pi.Web.Version))
		if _, err := k.Install(ctx, addonPackage(pi.Web)); err != nil {
			if ctx.Err() != nil {
				return err
			}
			fmt.Fprintln(stdout, said.Say("shell.web.failed", "why", err))
		}
	}
	fmt.Fprintln(stdout, said.Say("shell.first.done"))
	return nil
}

// byHand says how to install on this system what does not serve.
func byHand(stdout io.Writer, said *words.Words, found pi.Found) {
	fmt.Fprintln(stdout, said.Say("shell.first.by_hand"))
	if found.Node.Err != nil || oldNode(found) {
		fmt.Fprintln(stdout, nodeByHand(said))
	}
	if found.Pi.Err != nil {
		fmt.Fprintln(stdout, piByHand(said))
	}
}

// nodeByHand is how to install Node on this system.
func nodeByHand(said *words.Words) string {
	if runtime.GOOS == "windows" {
		return said.Say("shell.first.by_hand.node.windows")
	}
	return said.Say("shell.first.by_hand.node")
}

// piByHand is how to install the tested Pi.
func piByHand(said *words.Words) string {
	return said.Say("shell.first.by_hand.pi", "package", pi.Package, "version", pi.TestedVersion)
}

// addonByHand is how to put a in Pi by hand. The copies of nxy are not in the
// PATH, so without a pi or a node of the person that serves they are installed
// first.
func addonByHand(said *words.Words, a pi.Addon) string {
	install, err := pi.Locate()
	_, noPi := exec.LookPath("pi")
	var lines []string
	if err != nil || install.OwnNode {
		lines = append(lines, nodeByHand(said))
	}
	if noPi != nil || install.OwnPi {
		lines = append(lines, piByHand(said))
	}
	if len(lines) == 0 {
		return a.ByHand
	}
	return "\n" + strings.Join(append(lines, "  "+a.ByHand), "\n")
}

// olderPi is the warning of a Pi older than the tested one, and how to update it.
func olderPi(said *words.Words, have string, own bool) string {
	if own {
		return said.Say("shell.first.older.own", "have", have, "tested", pi.TestedVersion)
	}
	return said.Say("shell.first.older", "have", have, "tested", pi.TestedVersion, "package", pi.Package)
}

// checkShell is nxy shell --check: it shows Node, Pi, the bridge if it is used,
// the search of the web and the provider, and offers what is missing. errSaid if
// something still is, but for the search, which is optional.
func checkShell(stdin io.Reader, stdout io.Writer, said *words.Words, asks bool) error {
	found, missing := pi.Missing()
	k, err := shellTools()
	if err != nil {
		return err
	}
	showFound(stdout, said, found)
	need := needsOf(found, k)
	older := found.Pi.Err == nil && version.Compare(found.Pi.Version, pi.TestedVersion) < 0
	if older {
		fmt.Fprintln(stdout, olderPi(said, found.Pi.Version, found.Pi.Own))
		// the copy of nxy is updated here
		if found.Pi.Own && asks {
			need = shellNeeds{pi: true, node: need.node, web: lacksWeb()}
			if _, err := os.Stat(k.NodeExe()); err != nil {
				need.node = true
			}
		}
	}
	triedWeb := false
	switch {
	case need.any() && asks:
		// a no to an update leaves a Pi that serves
		err := offerInstall(stdin, stdout, said, k, found, need)
		if err != nil && (missing != nil || !errors.Is(err, errSaid)) {
			return err
		}
		triedWeb = need.web && err == nil
	case missing != nil && need.any():
		return errors.Join(missing, words.NewFault("shell.first.no_terminal"))
	}
	install, err := pi.Locate()
	if err != nil {
		_, missing = pi.Missing()
		return cmp.Or(missing, err)
	}
	if err := checkBridge(stdin, stdout, said, k, asks); err != nil {
		return err
	}
	lacksSearch, err := checkWeb(stdin, stdout, said, k, install, asks && !triedWeb)
	if err != nil {
		return err
	}
	var pending []string
	if lacksSearch {
		pending = append(pending, said.Say("shell.check.pending.web"))
	}
	if install.Older {
		pending = append(pending, said.Say("shell.check.pending.pi", "have", install.Version, "tested", pi.TestedVersion))
	}
	return checkProvider(stdout, said, install, pending)
}

// checkWeb shows whether the search of the web is there and loads in install, and
// offers to install it if it is not, does not or is older than the pinned one.
// lacks is that it is still so at the end. Neither a no nor a failure to install
// it is an error: the shell works without it.
func checkWeb(stdin io.Reader, stdout io.Writer, said *words.Words, k kit.Kit, install pi.Install, asks bool) (lacks bool, err error) {
	installed, broken, older := pi.WebState()
	var state string
	switch {
	case older != "":
		state = said.Say("shell.check.web_old", "have", older, "version", pi.Web.Version)
	case installed:
		dir, err := os.Getwd()
		if err != nil {
			return false, err
		}
		why := pi.WebFailure(pi.Options{Dir: dir, Install: &install, Words: said})
		if why == "" {
			fmt.Fprintln(stdout, said.Say("shell.check.web"))
			return false, nil
		}
		state, broken = said.Say("shell.check.web_unloadable", "why", why), true
	case broken:
		state = said.Say("shell.check.web_broken")
	default:
		state = said.Say("shell.check.web_missing")
	}
	fmt.Fprintln(stdout, state)
	if !asks {
		return true, nil
	}
	yes, err := offerAddon(stdin, stdout, said, k, pi.Web, state, said.Say("shell.web.plan"))
	if err != nil {
		return true, err
	}
	// answered here, it is not offered again on opening
	_ = webAnswers().MarkOffered()
	if !yes {
		fmt.Fprintln(stdout, said.Say("shell.web.declined", "command", addonByHand(said, pi.Web)))
		return true, nil
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	fmt.Fprintln(stdout, said.Say("shell.web.installing", "version", pi.Web.Version))
	p := addonPackage(pi.Web)
	p.Again = broken
	_, err = k.Install(ctx, p)
	switch {
	case ctx.Err() != nil:
		return true, words.NewFault("shell.first.cancelled")
	case err != nil:
		fmt.Fprintln(stdout, said.Say("shell.web.failed", "why", err))
		return true, nil
	}
	fmt.Fprintln(stdout, said.Say("shell.first.done"))
	return false, nil
}

// offerAddon asks to install a, under what was found of it.
func offerAddon(stdin io.Reader, stdout io.Writer, said *words.Words, k kit.Kit, a pi.Addon, state, notice string) (bool, error) {
	return chooseYes(stdin, stdout, said, addonQuestion(said, k, a, state, notice))
}

// addonQuestion is the question to install a, with what it brings.
func addonQuestion(said *words.Words, k kit.Kit, a pi.Addon, state, notice string) yesNo {
	ask := firstQuestion([]string{state})
	ask.detail = []string{said.Say("shell.first.plan")}
	for _, i := range addonItems(k, a) {
		ask.detail = append(ask.detail, said.Say("shell.first.item", "program", i.Name, "version", i.Version, "size", i.Size, "from", i.From, "folder", i.Folder))
	}
	ask.detail = append(ask.detail, notice)
	return ask
}

// checkProvider opens Pi, without a saved chat, to ask it for its models.
func checkProvider(stdout io.Writer, said *words.Words, install pi.Install, pending []string) (err error) {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	s, err := pi.Open(pi.Options{Dir: dir, Install: &install, Words: said, CheckLogin: true})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	if err := s.Ready(); err != nil && !errors.Is(err, pi.ErrNoModel) {
		return err
	}
	ready := s.Preflight()
	if ready != nil && !errors.Is(ready, pi.ErrNoProvider) {
		return ready
	}
	models, err := s.Models()
	if err != nil {
		return err
	}
	if pi.Bridged(models) {
		fmt.Fprintln(stdout, said.Say("shell.check.bridge"))
	}
	if ready != nil {
		fmt.Fprintln(stdout, said.Say("shell.check.no_provider"))
		return ready
	}
	var providers []string
	for _, m := range models {
		if !slices.Contains(providers, m.Provider) {
			providers = append(providers, m.Provider)
		}
	}
	fmt.Fprintln(stdout, said.Say("shell.check.provider", "providers", strings.Join(providers, ", ")))
	if len(pending) > 0 {
		fmt.Fprintln(stdout, said.Say("shell.check.pending", "what", strings.Join(pending, ", ")))
		return nil
	}
	fmt.Fprintln(stdout, said.Say("shell.check.complete"))
	return nil
}

// addonPackage is the package of a as the Kit installs it.
func addonPackage(a pi.Addon) kit.Package {
	return kit.Package{Program: a.Program, Name: a.Name, Version: a.Version, Entry: a.Entry}
}

// addonItems are what installing a brings: the Node of nxy too, if it is not
// there, as its npm is the one that installs.
func addonItems(k kit.Kit, a pi.Addon) []shell.SupplyItem {
	var out []shell.SupplyItem
	if _, err := os.Stat(k.NodeExe()); err != nil {
		out = append(out, shell.SupplyItem{Name: "Node", Version: kit.NodeVersion, From: k.Origin(), Folder: k.Folder(strings.ToLower("Node"), kit.NodeVersion), Size: nodeSize})
	}
	return append(out, shell.SupplyItem{Name: a.Name, Version: a.Version, From: kit.Registry, Folder: k.Folder(a.Program, a.Version), Size: a.Size})
}

// shellSupply is what the shell offers to install for a provider.
func shellSupply(said *words.Words) func(provider string) (shell.Supply, bool) {
	return func(provider string) (shell.Supply, bool) {
		a, needs := pi.AddonOf(provider)
		web := provider == pi.Web.Program // no provider: /config installs it
		if web {
			a, needs = pi.Web, true
		}
		k, err := shellTools()
		if !needs || err != nil {
			return shell.Supply{}, false
		}
		p := addonPackage(a)
		if web {
			a.Notice = "shell.web.plan"
			_, p.Again, _ = pi.WebState() // one left incomplete is installed over
		}
		return shell.Supply{
			Items:  addonItems(k, a),
			Notice: said.Say(a.Notice),
			ByHand: addonByHand(said, a),
			Install: func(ctx context.Context) error {
				_, err := k.Install(ctx, p)
				return err
			},
		}, true
	}
}

// checkBridge shows the bridge of Claude if it was left incomplete, or if new
// chats start on Claude without it, and offers to install it.
func checkBridge(stdin io.Reader, stdout io.Writer, said *words.Words, k kit.Kit, asks bool) error {
	installed, broken := pi.AddonState(pi.Bridge)
	state := "shell.check.bridge_broken"
	if !broken {
		dir, err := os.Getwd()
		if err != nil {
			return err
		}
		defaults, _, err := configFilePaths(dir)
		if err != nil {
			return err
		}
		if model, _ := shellDefaults(defaults); installed || !strings.HasPrefix(model, pi.Bridge+"/") {
			return nil
		}
		state = "shell.check.bridge_missing"
	}
	fmt.Fprintln(stdout, said.Say(state))
	if !asks {
		return words.NewFault("shell.first.no_terminal")
	}
	a, _ := pi.AddonOf(pi.Bridge)
	yes, err := offerAddon(stdin, stdout, said, k, a, said.Say(state), said.Say(a.Notice))
	if err != nil {
		return err
	}
	if !yes {
		fmt.Fprintln(stdout, said.Say("shell.supply.declined", "command", addonByHand(said, a)))
		return errSaid
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	fmt.Fprintln(stdout, said.Say("shell.supply.installing", "provider", pi.ProviderName(pi.Bridge)))
	p := addonPackage(a)
	p.Again = broken
	_, err = k.Install(ctx, p)
	switch {
	case ctx.Err() != nil:
		return words.NewFault("shell.first.cancelled")
	case err != nil:
		return errors.Join(err, words.NewFault("shell.first.retry"))
	}
	fmt.Fprintln(stdout, said.Say("shell.first.done"))
	return nil
}
