// Package version holds the build version. GoReleaser overrides Version
// with -ldflags -X.
package version

import (
	"strconv"
	"strings"
)

// Version is the nxy version; the shim pins the same string.
var Version = "2.5.0"

// parsed is X.Y.Z with an optional -rc.N; rc < 0 means a final release.
type parsed struct {
	n  [3]int
	rc int
}

func parse(s string) (parsed, bool) {
	p := parsed{rc: -1}
	core := s
	if i := strings.Index(s, "-"); i >= 0 {
		core = s[:i]
		pre := s[i+1:]
		if !strings.HasPrefix(pre, "rc.") {
			return p, false
		}
		n, err := strconv.Atoi(pre[3:])
		if err != nil || n < 0 {
			return p, false
		}
		p.rc = n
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

// Compare orders two versions (X.Y.Z or X.Y.Z-rc.N): -1, 0 or 1. A text that is not a version is lower than any version.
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
	for i := range pa.n {
		if pa.n[i] != pb.n[i] {
			if pa.n[i] < pb.n[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case pa.rc == pb.rc:
		return 0
	case pa.rc < 0:
		return 1
	case pb.rc < 0:
		return -1
	case pa.rc < pb.rc:
		return -1
	}
	return 1
}
