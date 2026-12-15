package nxydev

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	reFence      = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~")
	reInlineCode = regexp.MustCompile("`[^`\n]*`")
	reComment    = regexp.MustCompile(`(?s)<!--.*?-->`)
	reMdLink     = regexp.MustCompile(`!?\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	reHTMLAttr   = regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["']([^"']+)["']`)
	reSlashCmd   = regexp.MustCompile(`/nxy:([a-z][a-z0-9-]*)`)
)

// docFiles returns README.md plus the top-level docs/*.md, minus the
// gitignored local-only roadmap-debate.md.
func docFiles(t *testing.T) []string {
	t.Helper()
	files := []string{"README.md"}
	matches, err := filepath.Glob(filepath.Join("docs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range matches {
		if filepath.Base(m) == "roadmap-debate.md" {
			continue
		}
		files = append(files, m)
	}
	sort.Strings(files)
	return files
}

// blank replaces every match with the same number of newlines so line
// numbers stay valid.
func blank(re *regexp.Regexp, s string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		return strings.Repeat("\n", strings.Count(m, "\n"))
	})
}

func stripCode(s string) string {
	s = blank(reComment, s)
	s = blank(reFence, s)
	return blank(reInlineCode, s)
}

func TestDocLinks(t *testing.T) {
	for _, f := range docFiles(t) {
		raw, err := os.ReadFile(f)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		dir := filepath.Dir(f)
		for i, line := range strings.Split(stripCode(string(raw)), "\n") {
			var targets []string
			for _, m := range reMdLink.FindAllStringSubmatch(line, -1) {
				targets = append(targets, m[1])
			}
			for _, m := range reHTMLAttr.FindAllStringSubmatch(line, -1) {
				targets = append(targets, m[1])
			}
			for _, tg := range targets {
				low := strings.ToLower(tg)
				if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
					strings.HasPrefix(low, "mailto:") || strings.HasPrefix(tg, "#") {
					continue
				}
				if j := strings.Index(tg, "#"); j >= 0 {
					tg = tg[:j]
				}
				if tg == "" {
					continue
				}
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(tg))); err != nil {
					t.Errorf("%s:%d -> %s", f, i+1, tg)
				}
			}
		}
	}
}

func listNames(t *testing.T, dir, ext string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ext) {
			out[strings.TrimSuffix(e.Name(), ext)] = true
		}
	}
	return out
}

func nonEmpty(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Size() > 0
}

func checkPairs(t *testing.T, srcDir, srcExt, dstDir, dstExt string) {
	t.Helper()
	src := listNames(t, srcDir, srcExt)
	dst := listNames(t, dstDir, dstExt)
	for n := range src {
		if !nonEmpty(filepath.Join(dstDir, n+dstExt)) {
			t.Errorf("%s has no non-empty %s", filepath.Join(srcDir, n+srcExt), filepath.Join(dstDir, n+dstExt))
		}
	}
	for n := range dst {
		if !src[n] {
			t.Errorf("orphan %s: no %s", filepath.Join(dstDir, n+dstExt), filepath.Join(srcDir, n+srcExt))
		}
	}
}

// pngSize returns the canvas of a PNG without decoding the pixels.
func pngSize(t *testing.T, f string) (int, int, bool) {
	t.Helper()
	fh, err := os.Open(f)
	if err != nil {
		t.Errorf("%s: %v", f, err)
		return 0, 0, false
	}
	defer fh.Close()
	cfg, err := png.DecodeConfig(fh)
	if err != nil {
		t.Errorf("%s: %v", f, err)
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

// checkBanner: the banner is 2560x1440.
func checkBanner(t *testing.T, assets string) {
	t.Helper()
	banner := filepath.Join(assets, "brand", "banner.png")
	if w, h, ok := pngSize(t, banner); ok && (w != 2560 || h != 1440) {
		t.Errorf("%s is %dx%d, want 2560x1440", banner, w, h)
	}
}

// TestDocAssetsOnlyBannerAndDiagrams: no captures, no videos, and the render files do not name them.
func TestDocAssetsOnlyBannerAndDiagrams(t *testing.T) {
	assets := filepath.Join("docs", "assets")
	for _, d := range []string{"capturas", "video"} {
		if _, err := os.Stat(filepath.Join(assets, d)); err == nil {
			t.Errorf("%s must not exist", filepath.Join(assets, d))
		}
	}
	_ = filepath.WalkDir(assets, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".mp4") {
			t.Errorf("%s must not exist", p)
		}
		return nil
	})
	for _, f := range docFiles(t) {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "user-attachments") || strings.Contains(line, ".mp4") || strings.Contains(line, "assets/capturas") {
				t.Errorf("%s:%d links a video or capture", f, i+1)
			}
		}
	}
	for _, f := range []string{"render.sh", "render.ps1", filepath.Join("brand", "captura.cjs")} {
		raw, err := os.ReadFile(filepath.Join(assets, f))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		low := strings.ToLower(string(raw))
		for _, w := range []string{"tui", "video", "hyperframes"} {
			if strings.Contains(low, w) {
				t.Errorf("%s names %q", f, w)
			}
		}
	}
}

// TestDocsDoNotMentionTheTUI: README, docs and commands say nothing of the TUI or nxy action.
func TestDocsDoNotMentionTheTUI(t *testing.T) {
	for _, f := range []string{"commands/tui.md", "docs/tui.md", "docs/decidir.md"} {
		if _, err := os.Stat(filepath.FromSlash(f)); err == nil {
			t.Errorf("%s must not exist", f)
		}
	}
	re := regexp.MustCompile(`(?i)\bTUI\b|nxy tui|/nxy:tui|nxy action|decidir\.md`)
	files := docFiles(t)
	cmds, _ := filepath.Glob(filepath.Join("commands", "*.md"))
	files = append(files, cmds...)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if re.MatchString(line) {
				t.Errorf("%s:%d mentions the TUI or nxy action", f, i+1)
			}
		}
	}
}

func TestDocAssets(t *testing.T) {
	assets := filepath.Join("docs", "assets")
	checkBanner(t, assets)
	checkPairs(t, filepath.Join(assets, "diagrams"), ".html", filepath.Join(assets, "diagrams"), ".png")
	for n := range listNames(t, filepath.Join(assets, "diagrams"), ".png") {
		f := filepath.Join(assets, "diagrams", n+".png")
		if w, h, ok := pngSize(t, f); ok && (w != 2560 || h != 1440) {
			t.Errorf("%s is %dx%d, want 2560x1440", f, w, h)
		}
	}
}

func TestDocSlashCommands(t *testing.T) {
	for _, f := range docFiles(t) {
		raw, err := os.ReadFile(f)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			for _, m := range reSlashCmd.FindAllStringSubmatch(line, -1) {
				if _, err := os.Stat(filepath.Join("commands", m[1]+".md")); err != nil {
					t.Errorf("%s:%d -> /nxy:%s (no commands/%s.md)", f, i+1, m[1], m[1])
				}
			}
		}
	}
}

var (
	reReadmeVersion = regexp.MustCompile("Versión `(\\d+\\.\\d+\\.\\d+)`")
	reInstallVer    = regexp.MustCompile(`(?:\bv|bin/)(\d+\.\d+\.\d+)`)
)

func TestDocVersionMatchesPlugin(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var plugin struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &plugin); err != nil {
		t.Fatal(err)
	}
	if plugin.Version == "" {
		t.Fatal("plugin.json sin version")
	}
	checks := []struct {
		file string
		re   *regexp.Regexp
	}{
		{"README.md", reReadmeVersion},
		{filepath.Join("docs", "instalacion.md"), reInstallVer},
	}
	for _, c := range checks {
		doc, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatal(err)
		}
		ms := c.re.FindAllStringSubmatch(string(doc), -1)
		if len(ms) == 0 {
			t.Errorf("%s: no aparece ninguna versión (plugin.json: %s)", c.file, plugin.Version)
		}
		for _, m := range ms {
			if m[1] != plugin.Version {
				t.Errorf("%s: versión %s, plugin.json dice %s", c.file, m[1], plugin.Version)
			}
		}
	}
}
