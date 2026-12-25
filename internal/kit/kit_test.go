package kit

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// TestMain lets the test binary be the node that is downloaded, with its npm
// and the programs npm installs.
func TestMain(m *testing.M) {
	a := os.Args
	switch {
	case len(a) == 2 && a[1] == "--version":
		fmt.Println("v" + NodeVersion)
		os.Exit(0)
	case len(a) == 3 && a[1] == "linger":
		time.Sleep(2 * time.Second)
		_ = os.WriteFile(a[2], []byte("alive"), 0o644)
		os.Exit(0)
	case len(a) > 2 && strings.HasSuffix(a[1], "npm-cli.js"):
		os.Exit(fakeNPM(a[2:]))
	case len(a) == 3 && strings.HasSuffix(a[1], "cli.js") && a[2] == "--version":
		if b, err := os.ReadFile(a[1]); err != nil || string(b) == "broken" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func flag(args []string, name string) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// fakeNPM does what NXY_TEST_NPM says: ok, broken, other, fail or hang.
func fakeNPM(args []string) int {
	mode := os.Getenv("NXY_TEST_NPM")
	prefix, cache := flag(args, "--prefix"), flag(args, "--cache")
	name, version, _ := cutLast(args[len(args)-1], "@")
	pkg := filepath.Join(prefix, "node_modules", filepath.FromSlash(name))
	write := func(path, content string) {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, []byte(content), 0o644)
	}
	write(filepath.Join(cache, "entry"), "cached")
	write(filepath.Join(prefix, "argv"), strings.Join(args, "\n"))
	entry := "fine"
	switch mode {
	case "fail":
		write(filepath.Join(pkg, "half"), "half")
		fmt.Fprintln(os.Stderr, "E404 not there")
		return 1
	case "hang":
		exe, _ := os.Executable()
		c := exec.Command(exe, "linger", os.Getenv("NXY_TEST_SURVIVOR"))
		if err := c.Start(); err != nil {
			return 1
		}
		write(os.Getenv("NXY_TEST_STARTED"), "started")
		time.Sleep(time.Minute)
		return 1
	case "broken":
		entry = "broken"
	case "other":
		version = "0.0.1"
	}
	write(filepath.Join(pkg, "package.json"), `{"version":"`+version+`"}`)
	write(filepath.Join(pkg, "dist", "cli.js"), entry)
	return 0
}

func cutLast(s, sep string) (string, string, bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

type member struct {
	name, content, link string
}

// pack is an archive of those members, in the format its name says.
func pack(t *testing.T, name string, members []member) []byte {
	t.Helper()
	var b bytes.Buffer
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if strings.HasSuffix(name, ".zip") {
		z := zip.NewWriter(&b)
		for _, m := range members {
			h := &zip.FileHeader{Name: m.name, Method: zip.Store}
			content := m.content
			h.SetMode(0o755)
			if m.link != "" {
				h.SetMode(0o755 | fs.ModeSymlink)
				content = m.link
			}
			w, err := z.CreateHeader(h)
			check(err)
			_, err = w.Write([]byte(content))
			check(err)
		}
		check(z.Close())
		return b.Bytes()
	}
	g, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	w := tar.NewWriter(g)
	for _, m := range members {
		h := &tar.Header{Name: m.name, Mode: 0o755, Size: int64(len(m.content)), Typeflag: tar.TypeReg}
		if m.link != "" {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, m.link, 0
		}
		check(w.WriteHeader(h))
		_, err := w.Write([]byte(m.content))
		check(err)
	}
	check(w.Close())
	check(g.Close())
	return b.Bytes()
}

// world is a home with its tools folder and a server of the Node archive.
type world struct {
	kit          Kit
	home, path   string
	name         string
	archive      []byte
	served       []byte
	cut          bool
	asked        int
	sentSomebody bool
}

func nodeMembers(t *testing.T) (string, []member) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	system, ext, node, npm := runtime.GOOS, ".tar.gz", "bin/node", "lib/node_modules/npm/bin/npm-cli.js"
	if system == "windows" {
		system, ext, node, npm = "win", ".zip", "node.exe", "node_modules/npm/bin/npm-cli.js"
	}
	top := "node-v" + NodeVersion + "-" + system + "-" + arch
	return top + ext, []member{{name: top + "/" + node, content: string(program)}, {name: top + "/" + npm, content: "npm"}, {name: top + "/bin/npm", link: "../outside"}}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{home: t.TempDir()}
	name, members := nodeMembers(t)
	w.name, w.archive = name, pack(t, name, members)
	w.served = w.archive
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.asked++
		w.sentSomebody = w.sentSomebody || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != ""
		if r.URL.Path != "/v"+NodeVersion+"/"+w.name {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		body := w.served
		rw.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if w.cut {
			body = body[:len(body)/2]
		}
		rw.Write(body)
	}))
	t.Cleanup(s.Close)
	w.path = filepath.Join(w.home, ".nxy", "shell", "tools")
	w.kit = Kit{Dir: w.path, NodeURL: s.URL, Sums: map[string]string{w.name: fmt.Sprintf("%x", sha256.Sum256(w.archive))}}
	for _, v := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(v, w.home)
	}
	t.Setenv("NXY_TEST_NPM", "ok")
	for _, mine := range []string{".npmrc", ".pi/settings.json", "bin/node"} {
		put(t, filepath.Join(w.home, filepath.FromSlash(mine)), "of the person")
	}
	return w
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

// snapshot is what is under dir, leaving out the lock and, if given, a folder.
func snapshot(t *testing.T, dir, skip string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.Name() == "lock" {
			return err
		}
		if skip != "" && path == skip {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || d.IsDir() {
			if rel != "." {
				found = append(found, rel+"/")
			}
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		found = append(found, fmt.Sprintf("%s %d", rel, info.Size()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	return found
}

func said(t *testing.T, name string, err error, key string) {
	t.Helper()
	if !errors.Is(err, words.NewFault(key)) {
		t.Errorf("%s: %v; want %s", name, err, key)
		return
	}
	for _, lang := range []string{"es", "en"} {
		if text := words.New(lang).Error(err); strings.Contains(text, "kit.") || strings.Contains(text, "{") {
			t.Errorf("%s in %s: %q", name, lang, text)
		}
	}
}

var pi = Package{Program: "pi", Name: "@earendil-works/pi-coding-agent", Version: "1.11.0", Entry: "dist/cli.js"}

func TestKit(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	outside := snapshot(t, w.home, filepath.Join(w.home, ".nxy"))

	// What does not arrive whole and right leaves nothing.
	for _, f := range []struct {
		name, key string
		spoil     func(k *Kit)
	}{
		{"cut", "kit.cut", func(*Kit) { w.cut = true }},
		{"not there", "kit.cut", func(k *Kit) { k.NodeURL += "/elsewhere" }},
		{"wrong sum", "kit.sum", func(*Kit) { w.served = []byte("another") }},
		{"system without node", "kit.system", func(k *Kit) { k.OS = "plan9" }},
		{"does not start", "kit.run", func(k *Kit) {
			_, members := nodeMembers(t)
			members[0].content = "not a program"
			w.served = pack(t, w.name, members)
			k.Sums = map[string]string{w.name: fmt.Sprintf("%x", sha256.Sum256(w.served))}
		}},
		{"escapes", "kit.save", func(k *Kit) {
			_, members := nodeMembers(t)
			top, _, _ := strings.Cut(members[0].name, "/")
			w.served = pack(t, w.name, append(members, member{name: top + "/../../../../escaped", content: "x"}))
			k.Sums = map[string]string{w.name: fmt.Sprintf("%x", sha256.Sum256(w.served))}
		}},
	} {
		w.cut, w.served = false, w.archive
		k := w.kit
		f.spoil(&k)
		_, err := k.Install(ctx, pi)
		said(t, f.name, err, f.key)
		if left := snapshot(t, w.path, ""); len(left) > 0 {
			t.Errorf("%s left %v", f.name, left)
		}
	}
	w.cut, w.served = false, w.archive

	lock, err := platform.TryLock(filepath.Join(w.path, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.kit.Install(ctx, pi)
	said(t, "locked", err, "kit.busy")
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}

	// npm fails: Node, already whole, is kept, and nothing of the package is.
	put(t, filepath.Join(w.path, "tmp-dead", "file"), "of a run that died")
	for mode, key := range map[string]string{"fail": "kit.npm", "broken": "kit.run", "other": "kit.run"} {
		t.Setenv("NXY_TEST_NPM", mode)
		p := pi
		p.Starts = true
		_, err := w.kit.Install(ctx, p)
		said(t, mode, err, key)
		entries, _ := os.ReadDir(w.path)
		var names []string
		for _, e := range entries {
			if e.Name() != "lock" {
				names = append(names, e.Name())
			}
		}
		if !slices.Equal(names, []string{"node"}) {
			t.Errorf("%s left %v", mode, names)
		}
	}

	// Cancelling kills the whole tree and leaves what was there.
	started, survivor := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "survivor")
	t.Setenv("NXY_TEST_NPM", "hang")
	t.Setenv("NXY_TEST_STARTED", started)
	t.Setenv("NXY_TEST_SURVIVOR", survivor)
	before := snapshot(t, w.path, "")
	cancellable, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for range 3000 {
			if _, err := os.Stat(started); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	if _, err := w.kit.Install(cancellable, pi); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if after := snapshot(t, w.path, ""); !reflect.DeepEqual(after, before) {
		t.Errorf("cancelled left %v, it was %v", after, before)
	}
	time.Sleep(3 * time.Second)
	if _, err := os.Stat(survivor); err == nil {
		t.Error("a child of npm outlived the cancel")
	}

	// Trying again works, and what is whole is not asked for again.
	t.Setenv("NXY_TEST_NPM", "ok")
	put(t, filepath.Join(w.path, "pi", "1.10.0", "old"), "old")
	asked := w.asked
	p := pi
	p.Starts = true
	folder, err := w.kit.Install(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if folder != filepath.Join(w.path, "pi", "1.11.0") || w.asked != asked {
		t.Errorf("installed in %s, %d downloads", folder, w.asked-asked)
	}
	argv, err := os.ReadFile(filepath.Join(folder, "argv"))
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(string(argv), "\n")
	for _, want := range []string{"install", "--global=false", "--ignore-scripts", "--legacy-peer-deps", "--registry=https://registry.npmjs.org/", "@earendil-works/pi-coding-agent@1.11.0"} {
		if !slices.Contains(args, want) {
			t.Errorf("npm was not given %s: %v", want, args)
		}
	}
	for _, name := range []string{"--prefix", "--cache", "--userconfig", "--globalconfig"} {
		if !strings.HasPrefix(flag(args, name), w.path+string(filepath.Separator)) {
			t.Errorf("%s is %q, outside of the tools", name, flag(args, name))
		}
	}
	left := snapshot(t, w.path, "")
	for _, l := range left {
		if strings.HasPrefix(l, "tmp-") || strings.HasPrefix(l, filepath.Join("pi", "1.10.0")) || strings.Contains(l, "cache") {
			t.Errorf("%s is still there", l)
		}
	}
	t.Setenv("NXY_TEST_NPM", "fail")
	if _, err := w.kit.Install(ctx, p); err != nil || w.asked != asked {
		t.Errorf("already there: %v", err)
	}
	node, err := w.kit.Node(ctx)
	if err != nil || node.Exe != w.kit.NodeExe() || !strings.HasPrefix(node.Exe, filepath.Join(w.path, "node", NodeVersion)) {
		t.Errorf("node: %+v, %v", node, err)
	}

	if now := snapshot(t, w.home, filepath.Join(w.home, ".nxy")); !reflect.DeepEqual(now, outside) {
		t.Errorf("outside of nxy: %v, it was %v", now, outside)
	}
	if now := snapshot(t, filepath.Join(w.home, ".nxy"), w.path); !reflect.DeepEqual(now, []string{"shell/"}) {
		t.Errorf("outside of the tools: %v", now)
	}
	if w.sentSomebody {
		t.Error("the download said who asks")
	}

	// Both formats are unpacked alike: links are not made and nothing gets out.
	for _, name := range []string{"a.zip", "a.tar.gz"} {
		dir := t.TempDir()
		archive, into := filepath.Join(dir, name), filepath.Join(dir, "into")
		put(t, archive, string(pack(t, name, []member{{name: "top/sub/file", content: "x"}, {name: "top/link", link: "sub"}})))
		if err := unpack(ctx, archive, into); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := snapshot(t, into, ""); !reflect.DeepEqual(got, []string{"sub/", filepath.Join("sub", "file") + " 1"}) {
			t.Errorf("%s: %v", name, got)
		}
		for _, bad := range []string{"top/../../out", "../out", "/abs/out"} {
			put(t, archive, string(pack(t, name, []member{{name: bad, content: "x"}})))
			if err := unpack(ctx, archive, into); err == nil {
				t.Errorf("%s: %s passes", name, bad)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
			t.Errorf("%s: written outside", name)
		}
	}
}

func TestBuiltInSums(t *testing.T) {
	for _, system := range []string{"windows", "linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			name, ok := Kit{OS: system, Arch: arch}.archive()
			if !ok || len(sums[name]) != 64 {
				t.Errorf("%s/%s: no sum for %q", system, arch, name)
			}
		}
	}
}
