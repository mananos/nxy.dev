package kit

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	// Registry is where the packages come from.
	Registry   = "https://registry.npmjs.org/"
	npmTimeout = 15 * time.Minute
)

// npmInstall installs p into prefix with the npm of node, keeping in tmp all it
// writes. It runs no script of any package and reads no npmrc of the person, so
// neither their registry, their token nor their prefix count. A cancel kills
// npm and everything it started.
func npmInstall(ctx context.Context, node Node, tmp, prefix string, p Package) error {
	ctx, cancel := context.WithTimeout(ctx, npmTimeout)
	defer cancel()
	res, err := platform.RunTree(ctx, platform.TreeSpec{Dir: tmp, Keep: 4096, Argv: []string{node.Exe, node.NPM, "install",
		"--prefix", prefix,
		"--cache", filepath.Join(tmp, "cache"),
		// two files that are not there: npm refuses the same one twice
		"--userconfig", filepath.Join(tmp, "userrc"),
		"--globalconfig", filepath.Join(tmp, "globalrc"),
		"--registry=" + Registry,
		"--global=false", "--ignore-scripts", "--save-exact",
		// a package of Pi names Pi as its peer: npm would bring a second one, which
		// Pi itself does not do when it installs one
		"--legacy-peer-deps", "--no-audit", "--no-fund", "--no-update-notifier",
		p.Name + "@" + p.Version,
	}})
	if err == nil && res.Exit != 0 {
		err = fmt.Errorf("exit %d %s", res.Exit, strings.TrimSpace(res.Stderr))
	}
	if err != nil {
		return words.NewFault("kit.npm").Because(err)
	}
	return nil
}
