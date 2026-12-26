package shell

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/shell/match"
	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// projectFiles are the files an @ offers, as last read, and what was last found
// among them.
type projectFiles struct {
	all     []string
	reading bool
	at      time.Time // when they were last asked for

	sought bool // found is of query and of these files
	query  string
	found  []suggestion
}

// filesMost are the files in the list: further down it is quicker to write more.
const filesMost = 50

// offering are the files that have query in their path, those that have it in
// their name first. It is asked many times over for the same, so it is kept.
func (f *projectFiles) offering(query string) []suggestion {
	if f.sought && f.query == query {
		return f.found
	}
	var all []scored
	for _, file := range f.all {
		m, ok := match.Match(query, file)
		if !ok {
			continue
		}
		base := strings.LastIndexByte(file, '/') + 1
		if named, ok := match.Match(query, file[base:]); ok && query != "" {
			before := utf8.RuneCountInString(file[:base])
			for i := range named.At {
				named.At[i] += before
			}
			// above any match that is only of the path
			m = match.Result{Score: named.Score + 10, At: named.At}
		}
		all = append(all, scored{suggestion{ListEntry: render.ListEntry{Name: file, Match: m.At}, key: file, word: file}, m.Score})
	}
	found := best(all)
	f.sought, f.query, f.found = true, query, found[:min(len(found), filesMost)]
	return f.found
}

// due reports whether they are to be read again, as those there are have been
// there a while; from then on they are being read, until took.
func (f *projectFiles) due(now time.Time) bool {
	if f.reading || !f.at.IsZero() && now.Sub(f.at) < filesEvery {
		return false
	}
	f.reading, f.at = true, now
	return true
}

// took takes what was read, without the names that would not be seen as they
// are.
func (f *projectFiles) took(all []string) {
	f.all = slices.DeleteFunc(all, func(name string) bool { return strings.ContainsFunc(name, unicode.IsControl) })
	f.reading, f.sought = false, false
}
