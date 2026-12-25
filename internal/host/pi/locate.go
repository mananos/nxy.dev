package pi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// MinVersion is the oldest Pi whose protocol was read and tried.
const MinVersion = "1.10.0"

// The ways Locate fails, to be told apart with errors.Is.
var (
	ErrNoPi   = words.NewFault("pi.no_pi")
	ErrNoNode = words.NewFault("pi.no_node")
	ErrOldPi  = words.NewFault("pi.old_pi")
	// ErrOldNode is a node older than the one Pi says it needs.
	ErrOldNode = words.NewFault("pi.old_node")
)

// lookPath and nodeVersion are swapped by the tests.
var (
	lookPath    = exec.LookPath
	nodeVersion = realNodeVersion
)

func realNodeVersion(node string) (string, error) {
	out, err := exec.Command(node, "--version").Output()
	return string(out), err
}

// atLeast is the only form of engines.node that is checked: ">=X.Y.Z".
var atLeast = regexp.MustCompile(`^\s*>=\s*v?(\d+)(?:\.(\d+))?(?:\.(\d+))?\s*$`)

// minNode is the node engines asks for; empty when it cannot be read.
func minNode(engines string) string {
	m := atLeast.FindStringSubmatch(engines)
	if m == nil {
		return ""
	}
	return cmp.Or(m[1], "0") + "." + cmp.Or(m[2], "0") + "." + cmp.Or(m[3], "0")
}

// runNode asks node for its version.
func runNode(node string) (string, error) {
	out, err := nodeVersion(node)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoNode, words.NewFault("pi.node.cannot_run").Because(err))
	}
	have, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(out), "v"), "-")
	return have, nil
}

// haveNode compares node with what Pi asks of it, and returns its version. It is
// not run, and the version is empty, when what Pi asks cannot be read.
func haveNode(node, engines string) (string, error) {
	min := minNode(engines)
	if min == "" {
		return "", nil
	}
	have, err := runNode(node)
	if err == nil && version.Compare(have, min) < 0 {
		err = fmt.Errorf("%w: %w", ErrOldNode, words.NewFault("pi.node.version", "have", have, "min", min))
	}
	return have, err
}

// checkNode is haveNode for who only wants to know if it serves.
func checkNode(node, engines string) error {
	_, err := haveNode(node, engines)
	return err
}

// Install is a Pi ready to be launched.
type Install struct {
	Node    string
	CLI     string // dist/bundle/cli.js
	Version string
	// OwnNode and OwnPi say that it is the copy of nxy and not the person's.
	OwnNode, OwnPi bool
	Older          bool // than TestedVersion
}

// Argv runs Pi with node directly: the npm shims would put a shell in between.
func (i Install) Argv() []string { return []string{i.Node, i.CLI} }

// Locate finds Pi through NXY_PI (its cli.js or its pi executable); without it,
// the pi of the PATH if it serves, or else the copy of nxy. Node is the one of
// the PATH if it serves, or else the copy of nxy.
func Locate() (Install, error) {
	found, engines := findPi()
	if found.Err != nil {
		return Install{}, found.Err
	}
	node := findNode(engines)
	if node.Err != nil {
		return Install{}, node.Err
	}
	return Install{
		Node: node.Path, CLI: found.Path, Version: found.Version,
		OwnNode: node.Own, OwnPi: found.Own,
		Older: version.Compare(found.Version, TestedVersion) < 0,
	}, nil
}

// findPi is the Pi to use, with the node it asks for. What NXY_PI says is never
// replaced. When none serves, it is the person's with why it does not.
func findPi() (Part, string) {
	override := os.Getenv("NXY_PI")
	person, engines := personPi(override)
	if person.Err == nil || override != "" {
		return person, engines
	}
	if cli, v, own := ownPi(); cli != "" {
		return Part{Version: v, Path: cli, Own: true}, own
	}
	return person, engines
}

// personPi is the Pi of override, or of the PATH when it is empty.
func personPi(override string) (Part, string) {
	cli, err := findCLI(override)
	if err != nil {
		return Part{Err: err}, ""
	}
	v, engines, err := packageVersion(cli)
	if err != nil {
		return Part{Err: err}, ""
	}
	p := Part{Version: v, Path: cli}
	if version.Compare(v, MinVersion) < 0 {
		p.Err = fmt.Errorf("%w: %w", ErrOldPi, words.NewFault("pi.version", "have", v, "min", MinVersion))
	}
	return p, engines
}

// findNode is the node to run a Pi that asks for engines. When none serves, it
// is the person's with why it does not.
func findNode(engines string) Part {
	var p Part
	if node, err := lookPath("node"); err != nil {
		p.Err = fmt.Errorf("%w: %v", ErrNoNode, err)
	} else {
		p.Path = node
		p.Version, p.Err = haveNode(node, engines)
	}
	if p.Err == nil {
		return p
	}
	if exe, v := ownNode(engines); exe != "" {
		return Part{Version: v, Path: exe, Own: true}
	}
	return p
}

// findCLI goes from NXY_PI, or "pi" when it is empty, to Pi's cli.js.
func findCLI(override string) (string, error) {
	from := override
	if from == "" {
		from = "pi"
	}
	if !isJS(from) {
		p, err := lookPath(from)
		if err != nil {
			return "", fmt.Errorf("%w %w: %v", ErrNoPi, words.NewFault("pi.locate.hint"), err)
		}
		from = p
	}
	abs, err := filepath.Abs(from)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrNoPi, err)
	}
	// Unix: npm links pi to cli.js itself
	cli, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrNoPi, err)
	}
	if isJS(cli) {
		return cli, nil
	}
	// Windows: npm leaves a shim next to its node_modules
	cli = filepath.Join(filepath.Dir(abs), "node_modules", "@earendil-works", "pi-coding-agent", "dist", "bundle", "cli.js")
	if _, err := os.Stat(cli); err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoPi, words.NewFault("pi.locate.no_cli", "path", abs).Because(err))
	}
	return cli, nil
}

func isJS(path string) bool { return strings.EqualFold(filepath.Ext(path), ".js") }

// packageVersion reads, of the package.json two folders above dist/bundle, the
// version of Pi and the node it asks for.
func packageVersion(cli string) (v, node string, err error) {
	path := filepath.Join(filepath.Dir(cli), "..", "..", "package.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrNoPi, words.NewFault("pi.package.unreadable").Because(err))
	}
	var pkg struct {
		Version string `json:"version"`
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrNoPi, words.NewFault("pi.package.bad", "path", path).Because(err))
	}
	if pkg.Version == "" {
		return "", "", fmt.Errorf("%w: %w", ErrNoPi, words.NewFault("pi.package.no_version", "path", path))
	}
	return pkg.Version, pkg.Engines.Node, nil
}
