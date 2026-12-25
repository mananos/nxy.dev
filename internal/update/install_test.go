package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestMain lets the test binary be the program that is downloaded: asked for
// its version, it only ends well.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// published is a server of binaries and checksums, and what was asked of it.
type published struct {
	src     Source
	url     string
	program []byte
	files   map[string][]byte
	cut     map[string]bool
	asked   map[string]int
}

func publish(t *testing.T) *published {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	p := &published{program: program, files: map[string][]byte{}, cut: map[string]bool{}, asked: map[string]int{}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.asked[r.URL.Path]++
		body, ok := p.files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if p.cut[r.URL.Path] {
			body = body[:len(body)/2]
		}
		w.Write(body)
	}))
	t.Cleanup(s.Close)
	p.url, p.src = s.URL, Source{Origin: s.URL, OS: runtime.GOOS, Arch: runtime.GOARCH}
	return p
}

// release publishes v with that content and its right checksum.
func (p *published) release(v string, content []byte) Release {
	r := Release{Version: v, Asset: "nxy_" + v, Binary: p.url + "/" + v + "/bin", Sums: p.url + "/" + v + "/sums"}
	p.files["/"+v+"/bin"] = content
	p.files["/"+v+"/sums"] = fmt.Appendf(nil, "%x  other\n%x  %s\n", sha256.Sum256(nil), sha256.Sum256(content), r.Asset)
	return r
}

func (p *published) install(t *testing.T, dir, v, channel string) State {
	t.Helper()
	s, err := p.src.Install(context.Background(), dir, p.release(v, p.program), channel)
	if err != nil {
		t.Fatalf("install %s: %v", v, err)
	}
	return s
}

func binaryIn(dir, v string) string {
	return filepath.Join(dir, v, exeName(runtime.GOOS))
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// tree is every folder and file under dir, with the sum of what each holds. The
// lock is left out: it guards, it is not part of what is installed.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() == "lock" {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || d.IsDir() {
			found[rel] = "folder"
			return err
		}
		b, err := os.ReadFile(path)
		found[rel] = fmt.Sprintf("%x", sha256.Sum256(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func said(t *testing.T, name string, err error, key string) {
	t.Helper()
	if !errors.Is(err, words.NewFault(key)) {
		t.Errorf("%s: %v; want %s", name, err, key)
		return
	}
	for _, lang := range []string{"es", "en"} {
		if text := words.New(lang).Error(err); strings.Contains(text, "update.") || strings.Contains(text, "{") {
			t.Errorf("%s in %s: %q", name, lang, text)
		}
	}
}

func TestInstall(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "shell")
	put(t, filepath.Join(home, "bin", "2.9.0", exeName(runtime.GOOS)), "of the plugin")
	put(t, filepath.Join(home, "bin", "nxy.cmd"), "launcher of the plugin")
	plugin := tree(t, filepath.Join(home, "bin"))
	p := publish(t)

	if s := p.install(t, dir, "3.0.0", Stable); s.Current != "3.0.0" || s.Previous != "" || s.Channel != Stable {
		t.Errorf("first: %+v", s)
	}
	p.install(t, dir, "3.0.1", Stable)

	// What does not arrive whole and right changes nothing.
	failures := []struct {
		name, key string
		spoil     func(r *Release)
	}{
		{"cut binary", "update.cut", func(*Release) { p.cut["/3.1.0/bin"] = true }},
		{"cut checksums", "update.cut", func(*Release) { p.cut["/3.1.0/sums"] = true }},
		{"no binary", "update.cut", func(*Release) { delete(p.files, "/3.1.0/bin") }},
		{"no checksums", "update.sum", func(r *Release) { r.Sums = "" }},
		{"not listed", "update.sum", func(r *Release) { r.Asset = "nxy_else" }},
		{"wrong sum", "update.sum", func(*Release) { p.files["/3.1.0/bin"] = []byte("another") }},
		{"does not run", "update.run", func(r *Release) { *r = p.release("3.1.0", []byte("not a program")) }},
	}
	for _, f := range failures {
		clear(p.cut)
		r := p.release("3.1.0", p.program)
		f.spoil(&r)
		before := tree(t, dir)
		_, err := p.src.Install(context.Background(), dir, r, Beta)
		said(t, f.name, err, f.key)
		if after := tree(t, dir); !reflect.DeepEqual(after, before) {
			t.Errorf("%s left %v, it was %v", f.name, after, before)
		}
	}
	clear(p.cut)

	// Repairing the one in use with a download that fails keeps it.
	r := p.release("3.0.1", p.program)
	r.Sums = p.release("3.0.2", []byte("x")).Sums
	before := tree(t, dir)
	_, err := p.src.Install(context.Background(), dir, r, Stable)
	said(t, "repair", err, "update.sum")
	if after := tree(t, dir); !reflect.DeepEqual(after, before) {
		t.Errorf("repair left %v, it was %v", after, before)
	}

	lock, err := platform.TryLock(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	before = tree(t, dir)
	_, err = p.src.Install(context.Background(), dir, p.release("3.1.0", p.program), Stable)
	said(t, "locked", err, "update.busy")
	_, err = Back(dir)
	said(t, "back, locked", err, "update.busy")
	_, err = Choose(dir, Beta, "")
	said(t, "choose, locked", err, "update.busy")
	if after := tree(t, dir); !reflect.DeepEqual(after, before) {
		t.Errorf("locked left %v, it was %v", after, before)
	}
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}

	// What is there and right is not downloaded again.
	asked := p.asked["/3.0.0/bin"]
	if s := p.install(t, dir, "3.0.0", Stable); s.Current != "3.0.0" || s.Previous != "3.0.1" || p.asked["/3.0.0/bin"] != asked {
		t.Errorf("already there: %+v, %d downloads", s, p.asked["/3.0.0/bin"]-asked)
	}
	put(t, binaryIn(dir, "3.0.0"), "spoiled")
	if s := p.install(t, dir, "3.0.0", Stable); s.Previous != "3.0.1" || p.asked["/3.0.0/bin"] != asked+1 {
		t.Errorf("repair: %+v, %d downloads", s, p.asked["/3.0.0/bin"]-asked)
	}

	// Cleaning: dead temporaries, and the versions that are neither in use nor before.
	dead := []string{filepath.Join(dir, "state.99.tmp"), filepath.Join(dir, "3.0.0", "1.tmp.exe"), filepath.Join(dir, "2.9.5", "2.tmp")}
	for _, path := range dead {
		put(t, path, "dead")
	}
	put(t, binaryIn(dir, "2.9.9"), "old")
	put(t, filepath.Join(dir, "bin", "nxy"), "launcher of the shell")
	put(t, filepath.Join(dir, "notes", "mine"), "not a version")
	p.install(t, dir, "3.1.0-beta.1", Beta)
	left := tree(t, dir)
	for _, path := range append(dead, filepath.Join(dir, "2.9.9"), filepath.Join(dir, "2.9.5"), filepath.Join(dir, "3.0.1")) {
		if rel, _ := filepath.Rel(dir, path); left[rel] != "" {
			t.Errorf("%s is still there", rel)
		}
	}
	for _, path := range []string{binaryIn(dir, "3.1.0-beta.1"), binaryIn(dir, "3.0.0"), filepath.Join(dir, "bin", "nxy"), filepath.Join(dir, "notes", "mine")} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}

	// The one in use does not start: the previous one is kept, not the broken one.
	put(t, binaryIn(dir, "3.1.0-beta.1"), "spoiled")
	if s := p.install(t, dir, "3.2.0", Stable); s.Current != "3.2.0" || s.Previous != "3.0.0" {
		t.Errorf("over a broken one: %+v", s)
	}
	if s, err := Back(dir); err != nil || s.Current != "3.0.0" {
		t.Errorf("back after a broken one: %+v, %v", s, err)
	}

	if after := tree(t, filepath.Join(home, "bin")); !reflect.DeepEqual(after, plugin) {
		t.Errorf("the plugin changed: %v, it was %v", after, plugin)
	}
}
