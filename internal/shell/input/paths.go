package input

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	// ImageName matches the name, or the path, of a file that is an image.
	ImageName = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp)$`)
	drivePath = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	// bashPath is a drive as Git Bash writes it: /c/...
	bashPath = regexp.MustCompile(`^/([A-Za-z])/`)
)

// Paths are the full paths of images of a text that holds nothing else, as a
// terminal writes those of the files dragged to it: quoted, with their spaces
// escaped, as file:// or, on Windows, as Git Bash does. system is the GOOS. A
// path of the network, or of a device, is none: only looking at it, Windows gives
// that server the credentials, and the text may be anybody's. It is nil if there
// is anything else.
func Paths(text, system string) []string {
	words, ok := split(text, system == "windows")
	if !ok {
		return nil
	}
	var out []string
	for _, word := range words {
		path, ok := full(word, system == "windows")
		if !ok || !ImageName.MatchString(path) {
			return nil
		}
		out = append(out, path)
	}
	return out
}

// split parts a text in words, taking off quotes and escapes. On Windows the
// backslash parts folders, and a quote inside a path is of its name, but for the
// words that are written as a shell of Unix does: those that start with a /. It
// reports false for a quote not closed.
func split(text string, windows bool) (words []string, ok bool) {
	var word strings.Builder
	var quote rune
	started, shell := false, false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if !started {
			if unicode.IsSpace(r) {
				continue
			}
			first := r
			if (r == '"' || r == '\'') && i+1 < len(runes) {
				first = runes[i+1]
			}
			started, shell = true, !windows || first == '/'
			if r == '"' || r == '\'' {
				quote = r
				continue
			}
		}
		switch {
		case r == quote:
			quote = 0
		case r == '\\' && shell && quote != '\'' && i+1 < len(runes) &&
			(quote == 0 || strings.ContainsRune("\"\\$`", runes[i+1])):
			i++
			word.WriteRune(runes[i])
		case quote != 0:
			word.WriteRune(r)
		case unicode.IsSpace(r):
			words = append(words, word.String())
			word.Reset()
			started = false
		case shell && (r == '"' || r == '\''):
			quote = r
		default:
			word.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, false
	}
	if started {
		words = append(words, word.String())
	}
	return words, true
}

// full is the full path a word names, false if it names none or one of the
// network.
func full(word string, windows bool) (string, bool) {
	const scheme = "file://"
	converted := false
	if len(word) > len(scheme) && strings.EqualFold(word[:len(scheme)], scheme) {
		host, rest, _ := strings.Cut(word[len(scheme):], "/")
		if host != "" && !strings.EqualFold(host, "localhost") {
			return "", false
		}
		path, err := url.PathUnescape("/" + rest)
		if err != nil || !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
			return "", false
		}
		word, converted = path, true
		if windows && len(word) > 3 && drivePath.MatchString(word[1:]) {
			word = word[1:]
		}
	}
	switch {
	case strings.HasPrefix(word, `\\`), strings.HasPrefix(word, "//"):
		return "", false
	case strings.HasPrefix(word, "~/"), windows && strings.HasPrefix(word, `~\`):
		return word, true
	case !windows:
		return word, strings.HasPrefix(word, "/")
	}
	if m := bashPath.FindStringSubmatch(word); m != nil {
		word, converted = strings.ToUpper(m[1])+":"+word[2:], true
	}
	if converted {
		word = strings.ReplaceAll(word, "/", `\`)
	}
	return word, drivePath.MatchString(word)
}
