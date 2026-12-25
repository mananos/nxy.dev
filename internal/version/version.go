// Package version holds the build version. GoReleaser overrides Version
// with -ldflags -X.
package version

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Version is the nxy version; the shim pins the same string.
var Version = "2.9.0"

// The stages of one X.Y.Z, in release order.
const (
	stageBeta = iota
	stageRC
	stageFinal
)

// parsed is X.Y.Z with an optional -beta.N or -rc.N; pre is that N, 0 in a final release.
type parsed struct {
	n     [3]int
	stage int
	pre   int
}

func parse(s string) (parsed, bool) {
	p := parsed{stage: stageFinal}
	core, suffix, found := strings.Cut(s, "-")
	if found {
		name, num, _ := strings.Cut(suffix, ".")
		switch name {
		case "beta":
			p.stage = stageBeta
		case "rc":
			p.stage = stageRC
		default:
			return p, false
		}
		n, err := strconv.Atoi(num)
		if err != nil || n < 0 {
			return p, false
		}
		p.pre = n
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return p, false
	}
	for i, x := range parts {
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 {
			return p, false
		}
		p.n[i] = n
	}
	return p, true
}

// Stable reports whether v is a final release, X.Y.Z.
func Stable(v string) bool {
	p, ok := parse(v)
	return ok && p.stage == stageFinal
}

// Beta reports whether v is a beta, X.Y.Z-beta.N.
func Beta(v string) bool {
	p, ok := parse(v)
	return ok && p.stage == stageBeta
}

// Compare orders two versions (X.Y.Z, X.Y.Z-beta.N or X.Y.Z-rc.N; beta, then rc, then final):
// -1, 0 or 1. A text that is not a version is lower than any version.
func Compare(a, b string) int {
	pa, oka := parse(a)
	pb, okb := parse(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	return cmp.Or(
		slices.Compare(pa.n[:], pb.n[:]),
		cmp.Compare(pa.stage, pb.stage),
		cmp.Compare(pa.pre, pb.pre),
	)
}
