package update

import (
	"slices"
	"strings"
	"unicode"

	"github.com/mananos/nxy.dev/v2/internal/version"
)

// The channels: stable offers only final releases, beta the highest of all.
// Any other name is stable.
const (
	Stable = "stable"
	Beta   = "beta"
)

// lastWithoutShell and the releases before it bring no shell: none is offered.
const lastWithoutShell = "2.9.0"

// Note is what changes in one version: its text, or else the link to read it.
type Note struct {
	Version, Text, Link string
}

func offers(channel, v string) bool {
	return version.Compare(v, lastWithoutShell) > 0 && (channel == Beta || version.Stable(v))
}

// Latest is the highest release of the channel; false when it has none.
func Latest(releases []Release, channel string) (Release, bool) {
	var best Release
	for _, r := range releases {
		if offers(channel, r.Version) && (best.Version == "" || version.Compare(r.Version, best.Version) > 0) {
			best = r
		}
	}
	return best, best.Version != ""
}

// Notes are those of the versions of the channel after current and up to
// offered, the newest first.
func Notes(releases []Release, current, offered, channel string) []Note {
	var between []Release
	for _, r := range releases {
		if offers(channel, r.Version) && version.Compare(r.Version, current) > 0 && version.Compare(r.Version, offered) <= 0 {
			between = append(between, r)
		}
	}
	slices.SortFunc(between, func(a, b Release) int { return version.Compare(b.Version, a.Version) })
	var notes []Note
	for _, r := range between {
		n := Note{Version: r.Version, Text: plain(r.Notes)}
		if n.Text == "" {
			n.Link = r.Page
		}
		notes = append(notes, n)
	}
	return notes
}

// plain is a published text without the characters that give orders to the
// terminal.
func plain(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}
