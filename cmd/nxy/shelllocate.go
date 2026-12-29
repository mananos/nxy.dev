package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/mananos/nxy.dev/v2/internal/app"
	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/repomap"
	"github.com/mananos/nxy.dev/v2/internal/scout"
	"github.com/mananos/nxy.dev/v2/internal/session"
	"github.com/mananos/nxy.dev/v2/internal/tools"
)

// shellIndex is the repo map of each folder under root, so that the shell writes nothing in the
// project. Its size is that of the one of `nxy locate`; removing root only makes it be built again.
type shellIndex struct{ root string }

func (s shellIndex) at(dir string) string {
	return filepath.Join(s.root, session.ProjectDir(platform.FolderKey(dir), runtime.GOOS == "windows"))
}

func (s shellIndex) Info(dir string) (scout.IndexInfo, bool) {
	i := platform.RepoMapInfoIn(s.at(dir), nil)
	if i == nil {
		return scout.IndexInfo{}, false
	}
	return scout.IndexInfo{Files: i.Files, Symbols: i.Symbols, AgeMs: i.AgeMs}, true
}

func (s shellIndex) Build(dir string, force bool) (scout.IndexInfo, error) {
	r, err := platform.BuildRepoMapIn(dir, s.at(dir), force, nil)
	return scout.IndexInfo{Files: r.Files, Symbols: r.Symbols}, err
}

func (s shellIndex) Query(dir, term string, limit int) []repomap.Row {
	return platform.QueryRepoMapIn(s.at(dir), term, repomap.Opts{Limit: &limit}).Rows
}

// shellText searches with rg and, without it or when it fails, with the search of nxy.
type shellText struct{ rg rgSearch }

func (t *shellText) Available() bool { return true }

func (t *shellText) Search(ctx context.Context, dir, pattern string, o scout.RgOpts) scout.RgResult {
	if t.rg.Available() {
		if r := t.rg.Search(ctx, dir, pattern, o); r.OK {
			return r
		}
	}
	res := platform.TextSearch(ctx, dir, pattern, platform.TextOpts{MaxRows: o.MaxRows, MaxPerFile: o.MaxPerFile, Word: o.Word})
	out := scout.RgResult{OK: res.OK, Reason: res.Reason, Truncated: res.Truncated}
	for _, row := range res.Rows {
		out.Rows = append(out.Rows, scout.RgRow{Path: row.Path, Line: row.Line, Text: row.Text})
	}
	return out
}

// shellGraph is codegraph, looked for only once a folder that has its index asks.
type shellGraph struct {
	once sync.Once
	g    codegraph
}

func (s *shellGraph) graph() codegraph {
	s.once.Do(func() { s.g = codegraph{g: tools.NewGraph(os.Getenv)} })
	return s.g
}

func (s *shellGraph) Explore(ctx context.Context, dir, question string) scout.CodeResult {
	if !tools.HasIndex(dir, os.Getenv) {
		return scout.CodeResult{Reason: "no-index"}
	}
	return s.graph().Explore(ctx, dir, question)
}

func (s *shellGraph) Relations(ctx context.Context, dir, kind, symbol string) scout.CodeResult {
	if !tools.HasIndex(dir, os.Getenv) {
		return scout.CodeResult{Reason: "no-index"}
	}
	return s.graph().Relations(ctx, dir, kind, symbol)
}

func (s *shellGraph) Describe(dir string) string { return s.graph().Describe(dir) }

// newShellLocator is the search of nxy shell, under the user folder of nxy. Files with keys are
// never shown.
func newShellLocator(user string) app.Locator {
	return app.Locator{
		Index:  shellIndex{root: filepath.Join(user, "shell", "index")},
		Text:   &shellText{},
		Code:   &shellGraph{},
		Hidden: func(dir, path string) bool { return !pi.Shows(dir, path) },
	}
}

// shellPlacer is the search of nxy_locate. codegraph is left out where the
// config says so.
type shellPlacer struct{ app.Locator }

func (p shellPlacer) Places(ctx context.Context, dir, query string, o scout.SearchOpts) scout.Found {
	o.Codegraph = o.Codegraph && scoutUsesCodegraph(dir)
	return p.Locator.Places(ctx, dir, query, o)
}

// shellPlaceFinder is what the Pi of the shell searches places with; nil
// without a user folder of nxy to keep the index in.
func shellPlaceFinder() pi.Locator {
	user, err := platform.UserDir()
	if err != nil {
		return nil
	}
	return shellPlacer{newShellLocator(user)}
}
