package platform

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/jscompat"
	"github.com/mananos/nxy.dev/v2/internal/repomap"
)

// TextOpts narrows TextSearch; zero values are those of an rg search: 30 rows and 3 per file.
type TextOpts struct {
	MaxRows    int
	MaxPerFile int
	Word       bool
}

// TextRow is one line found, trimmed and at most 200 UTF-16 units.
type TextRow struct {
	Path string
	Line int
	Text string
}

// TextResult is the answer of TextSearch. Reason is "ok" or, out of time or cancelled, "exit-null".
type TextResult struct {
	OK        bool
	Reason    string
	Rows      []TextRow
	Truncated bool
}

const textSearchBudget = 10 * time.Second

// TextSearch is the search of a literal text for when rg is not there, over the source files of
// ListSourceFiles. As rg with --smart-case, a pattern with no capitals matches any of them.
func TextSearch(ctx context.Context, root, pattern string, o TextOpts) TextResult {
	if o.MaxRows <= 0 {
		o.MaxRows = 30
	}
	if o.MaxPerFile <= 0 {
		o.MaxPerFile = 3
	}
	ctx, cancel := context.WithTimeout(ctx, textSearchBudget)
	defer cancel()
	fold := !strings.ContainsFunc(pattern, unicode.IsUpper)
	files := ListSourceFiles(root)
	slices.SortFunc(files, func(a, b repomap.SourceFile) int { return strings.Compare(a.Rel, b.Rel) })
	rows := []TextRow{}
	for _, f := range files {
		if ctx.Err() != nil {
			return TextResult{Reason: "exit-null"}
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Rel)))
		if err != nil || slices.Contains(data, 0) {
			continue
		}
		found := 0
		for i, line := range strings.Split(string(data), "\n") {
			text := line
			if fold {
				text = strings.ToLower(line)
			}
			if !holds(text, pattern, o.Word) {
				continue
			}
			rows = append(rows, TextRow{Path: f.Rel, Line: i + 1, Text: jscompat.UTF16Prefix(jscompat.Trim(line), 200)})
			if len(rows) >= o.MaxRows {
				return TextResult{OK: true, Reason: "ok", Rows: rows, Truncated: true}
			}
			if found++; found >= o.MaxPerFile {
				break
			}
		}
	}
	return TextResult{OK: true, Reason: "ok", Rows: rows}
}

// holds reports whether the line has the pattern and, with word, as a whole word.
func holds(line, pattern string, word bool) bool {
	if !word {
		return strings.Contains(line, pattern)
	}
	part := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; from < len(line); {
		i := strings.Index(line[from:], pattern)
		if i < 0 {
			return false
		}
		start := from + i
		before, _ := utf8.DecodeLastRuneInString(line[:start])
		after, _ := utf8.DecodeRuneInString(line[start+len(pattern):])
		if !part(before) && !part(after) {
			return true
		}
		from = start + 1
	}
	return false
}
