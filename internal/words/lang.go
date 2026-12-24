package words

import "strings"

// Match is the language of a tag such as es, es-AR or es_AR.UTF-8: any Spanish
// is es, and everything else is en.
func Match(tag string) string {
	if i := strings.IndexAny(tag, "-_.@"); i >= 0 {
		tag = tag[:i]
	}
	if strings.EqualFold(tag, "es") {
		return "es"
	}
	return "en"
}

// Pick is the language of the first request that is not empty.
func Pick(asked ...string) string {
	for _, tag := range asked {
		if tag != "" {
			return Match(tag)
		}
	}
	return Match("")
}
