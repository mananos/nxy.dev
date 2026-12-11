package route

import (
	"path"
	"sort"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

// RaiseByPaths adds to decl the risk items whose glob matches a changed path. Raised items carry the
// file that raised them. It never removes an item or lowers the risk: an item already present is kept
// as it was, and a visual change stops being visual once something else is raised. Items 0 (or outside
// 1..6) in riskPaths are ignored. decl is not modified.
func RaiseByPaths(decl domain.RiskDecl, paths []string, riskPaths map[string]int) domain.RiskDecl {
	out := decl
	out.Items = append([]domain.RiskItem(nil), decl.Items...)
	globs := make([]string, 0, len(riskPaths))
	for g, n := range riskPaths {
		if n >= 1 && n <= 6 {
			globs = append(globs, g)
		}
	}
	sort.Strings(globs)
	raised := false
	for _, p := range paths {
		p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
		for _, g := range globs {
			n := riskPaths[g]
			if !matchGlob(g, p) || out.Has(n) {
				continue
			}
			out.Items = append(out.Items, domain.RiskItem{N: n, Why: p, Raised: true})
			raised = true
		}
	}
	if raised {
		out.Visual = false
	}
	return out
}

// matchGlob matches p against a glob where ** crosses folders. A glob without / matches the file
// name at any depth.
func matchGlob(glob, p string) bool {
	if !strings.Contains(glob, "/") {
		ok, _ := path.Match(glob, path.Base(p))
		return ok
	}
	return matchSegs(strings.Split(glob, "/"), strings.Split(p, "/"))
}

func matchSegs(g, p []string) bool {
	for len(g) > 0 {
		if g[0] == "**" {
			for i := 0; i <= len(p); i++ {
				if matchSegs(g[1:], p[i:]) {
					return true
				}
			}
			return false
		}
		if len(p) == 0 {
			return false
		}
		if ok, _ := path.Match(g[0], p[0]); !ok {
			return false
		}
		g, p = g[1:], p[1:]
	}
	return len(p) == 0
}
