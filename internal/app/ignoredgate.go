package app

import (
	"context"
	"path"
	"path/filepath"
	"strings"
)

// protectedSegment is true for a path part the main thread never writes, whatever git ignores.
func protectedSegment(seg string) bool {
	s := strings.ToLower(seg)
	return s == ".git" || s == ".nxy" || s == ".claude" || strings.HasPrefix(s, ".env")
}

// mainMayWrite is true when every file (original case) is one git ignores and none is protected
// (.git, .nxy, .claude, .env*) inside the repo: what is above its root does not count. Protected files are refused without asking git; git is asked once per
// repo, and any failure or doubt answers false.
func (h Hooks) mainMayWrite(ctx context.Context, ev HookEvent, files []string) bool {
	if h.Ignored == nil || h.Repos == nil || len(files) == 0 {
		return false
	}
	var abss []string
	for _, f := range files {
		p := strings.ReplaceAll(f, "\\", "/")
		if !isAbs(p) && ev.Cwd != "" {
			p = strings.ReplaceAll(ev.Cwd, "\\", "/") + "/" + p
		}
		p = strings.TrimRight(p, "/")
		abss = append(abss, normPathCase(p))
	}
	byRoot := map[string][]string{}
	var order []string
	for _, abs := range abss {
		root, ok := h.repoRootOf(abs)
		if !ok {
			return false
		}
		nr, na := normPath(root, ""), normPath(abs, "")
		if !within(nr, na) || na == nr {
			return false
		}
		rel := abs[len(strings.TrimSuffix(nr, "/"))+1:]
		for _, seg := range strings.Split(rel, "/") {
			if protectedSegment(seg) {
				return false
			}
		}
		if _, seen := byRoot[root]; !seen {
			order = append(order, root)
		}
		byRoot[root] = append(byRoot[root], rel)
	}
	for _, root := range order {
		got := h.Ignored.Ignored(ctx, root, byRoot[root])
		for _, rel := range byRoot[root] {
			if !got[rel] {
				return false
			}
		}
	}
	return true
}

// normPathCase cleans p keeping its case.
func normPathCase(p string) string { return path.Clean(p) }

// repoRootOf is the git root holding the file, found from its nearest existing folder.
func (h Hooks) repoRootOf(abs string) (string, bool) {
	d := filepath.ToSlash(filepath.Dir(filepath.FromSlash(abs)))
	for i := 0; i < 64; i++ {
		if root, ok := h.Repos.Root(d); ok && root != "" {
			return strings.ReplaceAll(root, "\\", "/"), true
		}
		up := filepath.ToSlash(filepath.Dir(filepath.FromSlash(d)))
		if up == d || up == "." || up == "" {
			break
		}
		d = up
	}
	return "", false
}
