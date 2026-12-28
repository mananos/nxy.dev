package pi

import (
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// How long, in characters, what an address says may be before it may be data.
const (
	longWord    = 30  // letters and digits together
	longSegment = 40  // a part of the path, between two slashes
	longLabel   = 30  // a part of the name of the host, between two dots
	longAddress = 100 // the name of the host, the path and what follows a #
)

// carries reports whether the address may take data with it: it has a query or a
// user, something encoded, or a part that is long or looks random. It goes only
// by how it is written: what is told with plain words is not seen.
func carries(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.RawQuery != "" || strings.Contains(address, "%") {
		return true
	}
	host := u.Hostname()
	rest := u.Path + u.Fragment
	// a = out of the query is one all the same
	if strings.Contains(rest, "=") || utf8.RuneCountInString(host+rest) > longAddress {
		return true
	}
	for _, label := range strings.Split(strings.ToLower(host), ".") {
		if strings.HasPrefix(label, "xn--") || utf8.RuneCountInString(label) > longLabel {
			return true
		}
	}
	segments := append(strings.Split(u.Path, "/"), strings.Split(u.Fragment, "/")...)
	if slices.ContainsFunc(segments, func(s string) bool { return utf8.RuneCountInString(s) > longSegment }) {
		return true
	}
	words := strings.FieldsFunc(host+"/"+u.Path+"/"+u.Fragment, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.ContainsFunc(words, random)
}

// random reports whether a word of an address is long or looks like a code: a
// number of 9 digits or more; 8 characters or more that go from letters to digits
// and back at least 3 times; or 12 or more that change between upper and lower
// case more than every other one.
func random(word string) bool {
	var length, digits, turns, changes int
	var last rune
	for _, r := range word {
		if unicode.IsDigit(r) {
			digits++
		}
		if length > 0 {
			if unicode.IsDigit(r) != unicode.IsDigit(last) {
				turns++
			}
			if unicode.IsUpper(r) && unicode.IsLower(last) || unicode.IsLower(r) && unicode.IsUpper(last) {
				changes++
			}
		}
		length, last = length+1, r
	}
	return length > longWord ||
		digits == length && length >= 9 ||
		length >= 8 && turns >= 3 ||
		length >= 12 && 2*changes > length
}
