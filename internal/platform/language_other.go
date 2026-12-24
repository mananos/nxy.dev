//go:build !windows && !darwin

package platform

func systemLanguage(getenv func(string) string) string {
	return posixLanguage(getenv)
}
