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

// checkNode compares node with what Pi asks of it, when it can be read.
func checkNode(node, engines string) error {
	m := atLeast.FindStringSubmatch(engines)
	if m == nil {
		return nil
	}
	min := cmp.Or(m[1], "0") + "." + cmp.Or(m[2], "0") + "." + cmp.Or(m[3], "0")
	out, err := nodeVersion(node)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoNode, words.NewFault("pi.node.cannot_run").Because(err))
	}
	have, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(out), "v"), "-")
	if version.Compare(have, min) < 0 {
		return fmt.Errorf("%w: %w", ErrOldNode, words.NewFault("pi.node.version", "have", have, "min", min))
	}
	return nil
}

// Install is a Pi ready to be launched.
type Install struct {
	Node    string
	CLI     string // dist/bundle/cli.js
	Version string
}

// Argv runs Pi with node directly: the npm shims would put a shell in between.
func (i Install) Argv() []string { return []string{i.Node, i.CLI} }

// Locate finds Pi through NXY_PI (its cli.js or its pi executable) or else the
// pi of the PATH, and checks its version and that node is there.
func Locate() (Install, error) {
	cli, err := findCLI(os.Getenv("NXY_PI"))
	if err != nil {
		return Install{}, err
	}
	v, engines, err := packageVersion(cli)
	if err != nil {
		return Install{}, err
	}
	if version.Compare(v, MinVersion) < 0 {
		return Install{}, fmt.Errorf("%w: %w", ErrOldPi, words.NewFault("pi.version", "have", v, "min", MinVersion))
	}
	node, err := lookPath("node")
	if err != nil {
		return Install{}, fmt.Errorf("%w: %v", ErrNoNode, err)
	}
	if err := checkNode(node, engines); err != nil {
		return Install{}, err
	}
	return Install{Node: node, CLI: cli, Version: v}, nil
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
