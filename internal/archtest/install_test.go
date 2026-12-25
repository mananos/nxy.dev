package archtest

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// shInstallText is a text of install/nxy.sh, and psInstallText one of
// install/nxy.ps1 inside the table of its language.
var (
	shInstallText = regexp.MustCompile(`^\s*(es|en):(install\.[a-z_]+)\) +echo '([^']*)' ;;\s*$`)
	psInstallLang = regexp.MustCompile(`^\s*(es|en) = @\{\s*$`)
	psInstallText = regexp.MustCompile(`^\s*'(install\.[a-z_]+)' = '([^']*)'\s*$`)
	installKey    = regexp.MustCompile(`\binstall\.[a-z_]+\b`)
)

// scriptTexts are the texts a script of the installer carries, by language.
func scriptTexts(src string) map[string]map[string]string {
	texts := map[string]map[string]string{"es": {}, "en": {}}
	lang := ""
	for line := range strings.Lines(src) {
		line = strings.TrimRight(line, "\n")
		if m := shInstallText.FindStringSubmatch(line); m != nil {
			texts[m[1]][m[2]] = m[3]
		} else if m := psInstallLang.FindStringSubmatch(line); m != nil {
			lang = m[1]
		} else if m := psInstallText.FindStringSubmatch(line); m != nil && lang != "" {
			texts[lang][m[1]] = m[2]
		}
	}
	return texts
}

// The installer runs before there is a binary: it carries its own copy of the
// texts, the repo and the last version without a shell, and each is the same as
// where it comes from.
func TestInstallScripts(t *testing.T) {
	catalogs := map[string]map[string]string{}
	for _, lang := range []string{"es", "en"} {
		var texts map[string]string
		if err := json.Unmarshal([]byte(readRepoFile(t, "internal", "words", "locales", lang+".json")), &texts); err != nil {
			t.Fatal(err)
		}
		catalogs[lang] = texts
	}
	mod := regexp.MustCompile(`(?m)^module github\.com/([^/\s]+/[^/\s]+)(?:/v[0-9]+)?\s*$`).FindStringSubmatch(readRepoFile(t, "go.mod"))
	last := regexp.MustCompile(`lastWithoutShell = "([^"]+)"`).FindStringSubmatch(readRepoFile(t, "internal", "update", "channel.go"))
	if mod == nil || last == nil {
		t.Fatal("go.mod or internal/update/channel.go: not found")
	}

	carried := map[string]bool{}
	for name, limit := range map[string]string{"nxy.sh": `(?m)^\s*min='([^']+)'`, "nxy.ps1": `(?m)^\s*\$min = '([^']+)'`} {
		src := readRepoFile(t, "install", name)
		if strings.HasPrefix(src, "\ufeff") {
			t.Errorf("%s starts with a BOM, which iex and sh read as a command", name)
		}
		texts := scriptTexts(src)
		if len(texts["es"]) == 0 {
			t.Errorf("%s: no texts", name)
		}
		for _, lang := range []string{"es", "en"} {
			for key, text := range texts[lang] {
				carried[key] = true
				if want := catalogs[lang][key]; text != want {
					t.Errorf("%s: %s %s is %q, the catalog says %q", name, lang, key, text, want)
				}
			}
		}
		for _, key := range installKey.FindAllString(src, -1) {
			for _, lang := range []string{"es", "en"} {
				if _, ok := texts[lang][key]; !ok {
					t.Errorf("%s: says %s and has no %s text for it", name, key, lang)
				}
			}
		}
		repo := regexp.MustCompile(`(?:/repos/|raw\.githubusercontent\.com/|github\.com/)([^/\s"']+/[^/\s"']+)`).FindAllStringSubmatch(src, -1)
		if len(repo) < 2 {
			t.Errorf("%s: names the repo %d times, want the list of releases and its own line", name, len(repo))
		}
		for _, m := range repo {
			if m[1] != mod[1] {
				t.Errorf("%s names %q, go.mod says %q", name, m[1], mod[1])
			}
		}
		if m := regexp.MustCompile(limit).FindStringSubmatch(src); m == nil || m[1] != last[1] {
			t.Errorf("%s: the last version without a shell is %v, internal/update says %q", name, m, last[1])
		}
	}
	for _, lang := range []string{"es", "en"} {
		for key := range catalogs[lang] {
			if strings.HasPrefix(key, "install.") && !carried[key] {
				t.Errorf("%s: no script of the installer says it", key)
			}
		}
	}
}
