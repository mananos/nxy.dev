package archtest

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/host/pi"
	"github.com/mananos/nxy.dev/v2/internal/kit"
)

// The Pi that CI installs, and the docs and the texts name, is the one the code
// pins; and there is a sum of Node for every system nxy is released for.
func TestPins(t *testing.T) {
	spec := regexp.MustCompile(regexp.QuoteMeta(pi.Package) + `@(\d+\.\d+\.\d+)`)
	named := func(src string, re *regexp.Regexp) []string {
		var out []string
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			out = append(out, m[1])
		}
		return out
	}

	// the tested one, and then the oldest one accepted
	ci := readRepoFile(t, ".github", "workflows", "ci.yml")
	if got, want := named(ci, spec), []string{pi.TestedVersion, pi.MinVersion}; !slices.Equal(got, want) {
		t.Errorf("ci.yml installs Pi %v, want %v", got, want)
	}
	contains(t, ".github/workflows/ci.yml", "NXY_FRESH_REAL", "-run '^TestShellFresh$'")

	docs, err := filepath.Glob(filepath.Join("..", "..", "docs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"README.md", "internal/words/locales/en.json", "internal/words/locales/es.json"}
	for _, d := range docs {
		paths = append(paths, "docs/"+filepath.Base(d))
	}
	// the ways the version of Pi is written besides its package
	written := []*regexp.Regexp{spec, regexp.MustCompile(`\| Pi \| (\d+\.\d+\.\d+) \|`), regexp.MustCompile(`instala Pi (\d+\.\d+\.\d+)`)}
	for _, p := range paths {
		src := readRepoFile(t, filepath.FromSlash(p))
		for _, re := range written {
			for _, v := range named(src, re) {
				if v != pi.TestedVersion {
					t.Errorf("%s names Pi %s, the pinned one is %s", p, v, pi.TestedVersion)
				}
			}
		}
	}
	// the search of the web, as its package and as its row
	web := []*regexp.Regexp{regexp.MustCompile(regexp.QuoteMeta(pi.Web.Name) + `@(\d+\.\d+\.\d+)`), regexp.MustCompile(`\| pi-web-access \| (\d+\.\d+\.\d+) \|`)}
	for _, p := range append(paths, "NOTICE") {
		src := readRepoFile(t, filepath.FromSlash(p))
		for _, re := range web {
			for _, v := range named(src, re) {
				if v != pi.Web.Version {
					t.Errorf("%s names %s %s, the pinned one is %s", p, pi.Web.Name, v, pi.Web.Version)
				}
			}
		}
	}
	contains(t, "docs/shell.md", "| pi-web-access | "+pi.Web.Version+" |", "npm:pi-web-access@"+pi.Web.Version)
	contains(t, "NOTICE", pi.Web.Name)
	// CI installs the pinned one, and runs the test with the real Pi
	for _, v := range named(ci, web[0]) {
		if v != pi.Web.Version {
			t.Errorf("ci.yml installs %s %s, the pinned one is %s", pi.Web.Name, v, pi.Web.Version)
		}
	}
	contains(t, ".github/workflows/ci.yml", pi.Web.Name+"@"+pi.Web.Version, "NXY_WEB_ACCESS", "|TestPiWeb|")
	contains(t, "docs/como-funciona.md", "instala Pi "+pi.TestedVersion, "TestedVersion")
	contains(t, "docs/shell.md", "| Pi | "+pi.TestedVersion+" |")

	release := readRepoFile(t, ".goreleaser.yaml")
	list := func(key string) []string {
		m := regexp.MustCompile(`(?m)^\s*` + key + `: \[([^\]]*)\]`).FindStringSubmatch(release)
		if m == nil {
			t.Fatalf(".goreleaser.yaml: no %s", key)
		}
		return strings.Split(strings.ReplaceAll(m[1], " ", ""), ",")
	}
	systems := map[string]string{"linux": "linux", "windows": "win", "darwin": "darwin"}
	arches := map[string]string{"amd64": "x64", "arm64": "arm64"}
	node := readRepoFile(t, "internal", "kit", "node.go")
	for _, system := range list("goos") {
		for _, arch := range list("goarch") {
			ext := ".tar.gz"
			if system == "windows" {
				ext = ".zip"
			}
			name := "node-v" + kit.NodeVersion + "-" + systems[system] + "-" + arches[arch] + ext
			if !regexp.MustCompile(`"` + regexp.QuoteMeta(name) + `":\s+"[0-9a-f]{64}"`).MatchString(node) {
				t.Errorf("internal/kit/node.go has no sum of %s", name)
			}
		}
	}
}
