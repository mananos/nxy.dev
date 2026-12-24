package platform

import "golang.org/x/sys/windows"

// systemLanguage is the first language of the interface of the user.
func systemLanguage(func(string) string) string {
	tags, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(tags) == 0 {
		return ""
	}
	return tags[0]
}
