package platform

import "strings"

// SystemLanguage is the tag of the language of the system, such as es_AR.UTF-8
// or en-US, "" when the system says none. Windows answers with the language of
// the interface of the user, without looking at getenv.
func SystemLanguage(getenv func(string) string) string {
	return systemLanguage(getenv)
}

// posixLanguage is what the first variable that is set says, in the order of
// POSIX. C and POSIX say no language.
func posixLanguage(getenv func(string) string) string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		tag := getenv(name)
		if tag == "" {
			continue
		}
		if base, _, _ := strings.Cut(tag, "."); base == "C" || base == "POSIX" {
			return ""
		}
		return tag
	}
	return ""
}

// macLanguage is the variables and, when they say nothing, what apple prints.
func macLanguage(getenv func(string) string, apple func() string) string {
	if tag := posixLanguage(getenv); tag != "" {
		return tag
	}
	return appleLanguage(apple())
}

// appleLanguage is the first language of the list that
// `defaults read -g AppleLanguages` prints, "" when out is not that list.
func appleLanguage(out string) string {
	list, opened := strings.CutPrefix(strings.TrimSpace(out), "(")
	list, closed := strings.CutSuffix(list, ")")
	if !opened || !closed {
		return ""
	}
	first, _, _ := strings.Cut(list, ",")
	return strings.Trim(strings.TrimSpace(first), `"`)
}
