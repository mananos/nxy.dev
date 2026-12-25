package archtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/version"
)

// releaseTagOK reports whether a tag can be released with that version pinned in
// the plugin: that same one, or a beta or an rc above it.
func releaseTagOK(tag, pinned string) bool {
	v, ok := strings.CutPrefix(tag, "v")
	if !ok || pinned == "" {
		return false
	}
	return v == pinned || strings.Contains(v, "-") && version.Compare(v, pinned) > 0
}

// The release workflow sets NXY_RELEASE_TAG to the tag it is publishing.
func TestReleaseTag(t *testing.T) {
	for _, c := range []struct {
		tag, pinned string
		ok          bool
	}{
		{"v2.9.0", "2.9.0", true},
		{"v3.0.0-beta.1", "2.9.0", true},
		{"v3.0.0-rc.2", "2.9.0", true},
		{"v2.9.1-beta.1", "2.9.0", true},
		{"v3.0.0", "2.9.0", false},
		{"v2.8.0", "2.9.0", false},
		{"v2.9.0-beta.1", "2.9.0", false},
		{"v2.9.0-rc.1", "2.9.0", false},
		{"v2.8.0-beta.1", "2.9.0", false},
		{"v3.0.0-alpha.1", "2.9.0", false},
		{"v3.0.0-beta", "2.9.0", false},
		{"3.0.0-beta.1", "2.9.0", false},
		{"v", "", false},
	} {
		if got := releaseTagOK(c.tag, c.pinned); got != c.ok {
			t.Errorf("releaseTagOK(%q, %q) = %v, want %v", c.tag, c.pinned, got, c.ok)
		}
	}

	if tag := os.Getenv("NXY_RELEASE_TAG"); tag != "" {
		pinned := regexp.MustCompile(`(?m)^NXY_VERSION=(\S+)$`).FindStringSubmatch(readRepoFile(t, "bin", "nxy.cmd"))
		if pinned == nil {
			t.Fatal("bin/nxy.cmd: no NXY_VERSION line")
		}
		if !releaseTagOK(tag, pinned[1]) {
			t.Errorf("tag %q cannot be released with %q pinned in bin/nxy.cmd", tag, pinned[1])
		}
	}

	contains(t, ".github/workflows/release.yml",
		"NXY_RELEASE_TAG: ${{ github.ref_name }}",
		"go test ./internal/archtest/ -run '^TestReleaseTag$' -count=1")
	// A beta or an rc is published as a prerelease.
	contains(t, ".goreleaser.yaml", "\n  prerelease: auto\n")
}

func contains(t *testing.T, path string, texts ...string) {
	t.Helper()
	src := readRepoFile(t, filepath.FromSlash(path))
	for _, text := range texts {
		if !strings.Contains(src, text) {
			t.Errorf("%s does not have %q", path, text)
		}
	}
}

// The notes of a release are the message of its annotated tag.
func TestReleaseNotes(t *testing.T) {
	script, err := filepath.Abs(filepath.Join("..", "..", ".github", "scripts", "tag-notes.sh"))
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid",
			"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid")
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, stderr.String())
		}
		return string(out)
	}
	// An alias with ! runs in the sh of git, also on Windows.
	notes := func(tag string) string {
		t.Helper()
		return git("-c", "alias.tagnotes=!sh", "tagnotes", filepath.ToSlash(script), tag)
	}
	message := "Charlas más rápidas.\nLa \"shell\" guarda $HOME y `date`.\n\nY 'más': $(exit 1).\n"
	signature := "-----BEGIN SSH SIGNATURE-----\nabc\n-----END SSH SIGNATURE-----\n"
	write := func(name, text string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "the message of the commit")
	git("tag", "-a", "v3.0.0", "-F", write("plain", message))
	git("tag", "-a", "v3.0.1", "-F", write("signed", message+signature))
	git("tag", "v3.0.2")

	for tag, want := range map[string]string{"v3.0.0": message, "v3.0.1": message, "v3.0.2": ""} {
		if got := notes(tag); got != want {
			t.Errorf("%s: notes = %q, want %q", tag, got, want)
		}
	}

	// checkout leaves the tag without its message: it is fetched again.
	contains(t, ".github/workflows/release.yml",
		`git fetch --force origin "refs/tags/$GITHUB_REF_NAME:refs/tags/$GITHUB_REF_NAME"`,
		`bash .github/scripts/tag-notes.sh "$GITHUB_REF_NAME"`,
		"NXY_RELEASE_NOTES<<$end")
	contains(t, ".goreleaser.yaml", `header: '{{ envOrDefault "NXY_RELEASE_NOTES" "" }}'`)
}
