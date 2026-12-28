package install

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/setup"
	"github.com/mananos/nxy.dev/v2/internal/tools"
	"github.com/mananos/nxy.dev/v2/internal/update"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const rawMain = "https://raw.githubusercontent.com/mananos/nxy.dev/main"

// offered is one release the fake publishes: file is its binary.
type offered struct {
	v, file  string
	bad, cut bool
}

// installHost serves what the installer asks GitHub for: its scripts, the list
// of releases and their files.
type installHost struct {
	server *httptest.Server
	mu     sync.Mutex
	wrong  []string // requests that say more than what they ask for
}

func fakeInstallHost(t *testing.T, releases ...offered) *installHost {
	t.Helper()
	root := repoRoot(t)
	h := &installHost{}
	asset := func(v string) string {
		name := "nxy_" + v + "_" + runtime.GOOS + "_" + runtime.GOARCH
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		return name
	}
	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		script := strings.HasPrefix(r.URL.Path, "/main/install/")
		// the script itself is asked for by the line of the person
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" ||
			!script && (r.Header.Get("User-Agent") != "nxy" || r.Header.Get("Referer") != "") {
			h.mu.Lock()
			h.wrong = append(h.wrong, fmt.Sprintf("%s %s %v", r.Method, r.URL.Path, r.Header))
			h.mu.Unlock()
		}
		if script {
			b, err := os.ReadFile(filepath.Join(root, "install", filepath.Base(r.URL.Path)))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write(b)
			return
		}
		var listed []map[string]any
		for _, p := range releases {
			base := "/dl/v" + p.v + "/"
			switch r.URL.Path {
			case base + asset(p.v), base + "checksums.txt":
				content, err := os.ReadFile(p.file)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				if strings.HasSuffix(r.URL.Path, "checksums.txt") {
					sum := sha256.Sum256(content)
					if p.bad {
						sum = sha256.Sum256(nil)
					}
					fmt.Fprintf(w, "%x  nxy_%s_plan9_amd64\n%x  %s\n", sha256.Sum256(nil), p.v, sum, asset(p.v))
					return
				}
				w.Header().Set("Content-Length", strconv.Itoa(len(content)))
				if p.cut {
					content = content[:len(content)/2]
				}
				w.Write(content)
				return
			}
			var assets []map[string]string
			for _, name := range []string{"nxy_" + p.v + "_plan9_amd64", asset(p.v), "checksums.txt"} {
				assets = append(assets, map[string]string{"name": name, "browser_download_url": h.server.URL + base + name})
			}
			// notes that look like the list itself are not read as it
			listed = append(listed, map[string]any{"tag_name": "v" + p.v, "assets": assets,
				"body": `"browser_download_url": "` + h.server.URL + `/dl/v99.0.0/` + asset("99.0.0") + `"`})
		}
		if r.URL.Path != "/repos/mananos/nxy.dev/releases" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(listed)
	}))
	t.Cleanup(func() {
		h.server.Close()
		if len(h.wrong) > 0 {
			t.Errorf("requests that say too much: %v", h.wrong)
		}
	})
	return h
}

// isolate points the user folders of the process at a temporary one.
func isolate(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("NXY_HOME", d)
	t.Setenv("HOME", d)
	t.Setenv("USERPROFILE", d)
	t.Setenv("NXY_RTK_PATH", "")
}

// jsPlatform names the OS as the setup plans do (process.platform of node).
func jsPlatform(goos string) string {
	if goos == "windows" {
		return "win32"
	}
	return goos
}

// pasteTarget is where a line of the docs is pasted.
type pasteTarget struct {
	name string
	ps   bool // the line is the one of PowerShell
	argv func(t *testing.T, line string) []string
}

func pasteTargets(t *testing.T) []pasteTarget {
	t.Helper()
	var out []pasteTarget
	typed := func(argv []string) func(*testing.T, string) []string {
		return func(_ *testing.T, line string) []string { return append(append([]string{}, argv...), line) }
	}
	for _, sh := range shells(t) {
		out = append(out, pasteTarget{name: sh.Name, argv: typed(sh.Argv)})
		if !sh.PS && runtime.GOOS == "windows" {
			out = append(out, pasteTarget{name: sh.Name + " with the line of PowerShell", ps: true, argv: typed(sh.Argv)})
		} else if sh.PS {
			out[len(out)-1].ps = true
		}
	}
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("pwsh"); err == nil {
			out = append(out, pasteTarget{name: "pwsh", ps: true, argv: typed([]string{p, "-NoProfile", "-NonInteractive", "-Command"})})
		}
		out = append(out, pasteTarget{name: "cmd", ps: true, argv: func(t *testing.T, line string) []string {
			// in a file, so that no quote is rewritten on the way to cmd
			// not in t.TempDir: cmd cuts a path at a comma, and it is named after the test
			dir, err := os.MkdirTemp("", "line")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			path := filepath.Join(dir, "line.cmd")
			if err := os.WriteFile(path, []byte("@"+line+"\r\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return []string{"cmd.exe", "/d", "/c", path}
		}})
	}
	return out
}

// line is the line of the docs for this terminal, served by h, with the extra
// arguments the docs do not carry.
func (c pasteTarget) line(d docLines, h *installHost, beta bool, extra ...string) string {
	line := d.SH
	switch {
	case c.ps && (beta || len(extra) > 0):
		line = d.PSBeta
	case c.ps:
		line = d.PS
	case beta:
		line = d.SHBeta
	}
	if len(extra) > 0 {
		add := strings.Join(extra, " ")
		switch {
		case c.ps && beta:
			line = strings.TrimSuffix(line, `"`) + " " + add + `"`
		case c.ps:
			line = strings.TrimSuffix(line, ` beta"`) + " " + add + `"`
		case beta:
			line += " " + add
		default:
			line += " -s -- " + add
		}
	}
	return strings.ReplaceAll(line, rawMain, h.server.URL+"/main")
}

// installRun is one install: the user folder and where its temporaries go.
type installRun struct {
	user, home, tmp string
	lang            string // of the sh script; on Windows both take the system's
}

func newInstall(t *testing.T) installRun {
	t.Helper()
	return installRun{user: userFolder(t), home: t.TempDir(), tmp: t.TempDir(), lang: "es"}
}

func (in installRun) env(h *installHost) map[string]string {
	tag := map[string]string{"es": "es_AR.UTF-8", "en": "en_US.UTF-8"}[in.lang]
	return map[string]string{"NXY_HOME": in.user, "NXY_UPDATE_URL": h.server.URL, "HOME": in.home, "LC_ALL": tag,
		"TMP": in.tmp, "TEMP": in.tmp, "TMPDIR": filepath.ToSlash(in.tmp)}
}

func (in installRun) paste(t *testing.T, h *installHost, c pasteTarget, line string) result {
	t.Helper()
	r := runProgram(t, in.home, in.env(h), "", c.argv(t, line)...)
	left, _ := filepath.Glob(filepath.Join(in.tmp, "nxy*"))
	if len(left) > 0 {
		t.Errorf("%s left temporaries: %v\n%s%s", c.name, left, r.Stdout, r.Stderr)
	}
	return r
}

// bare leaves only what every code page writes the same, and no space: a console
// cuts long lines.
func bare(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] > ' ' && s[i] < 0x80 {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func said(r result, text string) bool { return strings.Contains(bare(r.Stdout+r.Stderr), bare(text)) }

// words is the catalog the script of that terminal speaks in.
func (in installRun) words(t *testing.T, c pasteTarget) *words.Words {
	t.Helper()
	if !c.ps && runtime.GOOS != "windows" {
		return words.New(in.lang)
	}
	// Windows says its language, whatever the variables say
	return words.New(words.Match(platform.SystemLanguage(os.Getenv)))
}

func installedState(t *testing.T, user, channel, current, previous string) {
	t.Helper()
	s, err := update.ReadState(filepath.Join(user, "shell"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Channel != channel || s.Current != current || s.Previous != previous {
		t.Errorf("state: channel=%q current=%q previous=%q, want %q %q %q", s.Channel, s.Current, s.Previous, channel, current, previous)
	}
}

// holdProgram opens the program that is downloaded to tmp, which on Windows keeps
// it from being removed, until a moment after the file done is there. It says
// whether it got to do so before stop.
func holdProgram(tmp, done string, stop <-chan struct{}) bool {
	waits := func(ready func() bool) bool {
		for !ready() {
			select {
			case <-stop:
				return false
			case <-time.After(5 * time.Millisecond):
			}
		}
		return true
	}
	if !waits(func() bool { _, err := os.Stat(done); return err == nil }) {
		return false
	}
	programs, _ := filepath.Glob(filepath.Join(tmp, "nxy*", "nxy*"))
	for _, p := range programs {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		time.Sleep(1500 * time.Millisecond)
		_ = f.Close()
		return true
	}
	return false
}

func TestShellInstall(t *testing.T) {
	d := installLines(t)
	isolate(t)
	stable := buildNxy(t, "3.0.0")
	beta := buildNxy(t, "3.1.0-beta.1")
	fake := buildInstalled(t)
	published := []offered{
		{v: "2.9.0", file: fake}, {v: "3.0.0", file: stable},
		{v: "3.1.0-beta.1", file: beta}, {v: "3.0.0-rc.1", file: fake},
	}
	all := pasteTargets(t)
	// one terminal per script, for what does not depend on the terminal
	var scripts []pasteTarget
	for _, c := range all {
		if len(scripts) == 0 || c.ps != scripts[0].ps && len(scripts) == 1 {
			scripts = append(scripts, c)
		}
	}

	ok := func(t *testing.T, r result) {
		t.Helper()
		if r.Code != 0 {
			t.Fatalf("code=%d stdout=%q stderr=%q", r.Code, r.Stdout, r.Stderr)
		}
	}
	runs := func(t *testing.T, user, want string) {
		t.Helper()
		for _, c := range consoles(t) {
			wantRun(t, c.Run(t, user, "", nil, "version"), 0, want+"\n")
		}
	}

	t.Run("stable, then beta, then stable", func(t *testing.T) {
		h := fakeInstallHost(t, published...)
		for _, c := range all {
			in := newInstall(t)
			ok(t, in.paste(t, h, c, c.line(d, h, false, "--no-path")))
			installedState(t, in.user, "stable", "3.0.0", "")
			ok(t, in.paste(t, h, c, c.line(d, h, true, "--no-path")))
			installedState(t, in.user, "beta", "3.1.0-beta.1", "3.0.0")
			r := in.paste(t, h, c, c.line(d, h, false, "--no-path"))
			ok(t, r)
			installedState(t, in.user, "stable", "3.0.0", "3.1.0-beta.1")
			if !said(r, in.words(t, c).Say("install.downloading", "version", "3.0.0")) {
				t.Errorf("%s: %q %q", c.name, r.Stdout, r.Stderr)
			}
			if _, err := os.Stat(filepath.Join(in.user, "bin")); err == nil {
				t.Error("made the folder of the plugin")
			}
		}
	})

	// Windows, or its antivirus, may hold the program for a moment after it ends
	t.Run("a program still held", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("an open file can be removed")
		}
		h := fakeInstallHost(t, published...)
		for _, c := range scripts {
			in := newInstall(t)
			held, stop := make(chan bool, 1), make(chan struct{})
			go func() { held <- holdProgram(in.tmp, filepath.Join(in.user, "shell", "state"), stop) }()
			ok(t, in.paste(t, h, c, c.line(d, h, false, "--no-path")))
			close(stop)
			if !<-held {
				t.Errorf("%s: the program was not held after it ended", c.name)
			}
			installedState(t, in.user, "stable", "3.0.0", "")
		}
	})

	t.Run("the highest beta", func(t *testing.T) {
		for _, c := range []struct {
			want string
			of   []string
		}{
			{"3.1.0-beta.1", []string{"3.0.0", "3.1.0-beta.1"}},
			{"3.1.0-rc.1", []string{"3.1.0-beta.10", "3.1.0-rc.1", "3.1.0-beta.2"}},
			{"3.10.0", []string{"3.9.0", "3.10.0-rc.2", "3.10.0", "3.2.0"}},
		} {
			var releases []offered
			for _, v := range c.of {
				releases = append(releases, offered{v: v, file: fake})
			}
			h := fakeInstallHost(t, releases...)
			for _, term := range scripts {
				in := newInstall(t)
				// the stand-in does not install: what was chosen is what is told
				r := in.paste(t, h, term, term.line(d, h, true, "--no-path"))
				if !said(r, in.words(t, term).Say("install.downloading", "version", c.want)) {
					t.Errorf("%s %v: %q %q", term.name, c.of, r.Stdout, r.Stderr)
				}
			}
		}
	})

	t.Run("no stable with a shell", func(t *testing.T) {
		h := fakeInstallHost(t, offered{v: "2.9.0", file: fake}, offered{v: "3.0.0-beta.1", file: beta})
		for _, c := range scripts {
			in := newInstall(t)
			r := in.paste(t, h, c, c.line(d, h, false, "--no-path"))
			line := d.SHBeta
			if c.ps {
				line = d.PSBeta
			}
			if !said(r, in.words(t, c).Say("install.no_stable")) || !said(r, line) {
				t.Errorf("%s: %q %q", c.name, r.Stdout, r.Stderr)
			}
			if _, err := os.Stat(in.user); err == nil {
				t.Errorf("%s: left something:\n%s", c.name, tree(t, in.user))
			}
		}
	})

	t.Run("nothing published, and no network", func(t *testing.T) {
		h := fakeInstallHost(t, offered{v: "2.9.0", file: fake})
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		for _, c := range scripts {
			in := newInstall(t)
			// the lines as they are: there is nothing they could install
			r := in.paste(t, h, c, c.line(d, h, false))
			if !said(r, in.words(t, c).Say("install.no_stable")) {
				t.Errorf("%s: %q %q", c.name, r.Stdout, r.Stderr)
			}
			r = in.paste(t, h, c, c.line(d, h, true))
			if !said(r, in.words(t, c).Say("install.none")) {
				t.Errorf("%s: %q %q", c.name, r.Stdout, r.Stderr)
			}
			env := in.env(h)
			env["NXY_UPDATE_URL"] = gone.URL
			r = runProgram(t, in.home, env, "", c.argv(t, c.line(d, h, false))...)
			if !said(r, in.words(t, c).Say("install.offline")) {
				t.Errorf("%s offline: %q %q", c.name, r.Stdout, r.Stderr)
			}
			if _, err := os.Stat(in.user); err == nil {
				t.Errorf("%s: left something", c.name)
			}
		}
	})

	t.Run("a failure changes nothing", func(t *testing.T) {
		broken := filepath.Join(t.TempDir(), "broken")
		if err := os.WriteFile(broken, []byte("broken\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct {
			release offered
			keys    []string
		}{
			// Windows PowerShell may take a cut download as whole: the sum tells
			"cut":            {offered{v: "3.0.0", file: stable, cut: true}, []string{"install.cut", "install.sum"}},
			"wrong sum":      {offered{v: "3.0.0", file: stable, bad: true}, []string{"install.sum"}},
			"does not start": {offered{v: "3.0.0", file: broken}, []string{"install.run"}},
		} {
			h := fakeInstallHost(t, c.release)
			for _, term := range scripts {
				in := newInstall(t)
				installShell(t, in.user, fake, "2.9.5")
				installPlugin(t, in.user, fake, "2.9.0")
				was := tree(t, in.user)
				r := in.paste(t, h, term, term.line(d, h, false, "--no-path"))
				told := false
				for _, key := range c.keys {
					told = told || said(r, in.words(t, term).Say(key))
				}
				if !told {
					t.Errorf("%s, %s: %q %q", name, term.name, r.Stdout, r.Stderr)
				}
				if got := tree(t, in.user); got != was {
					t.Errorf("%s, %s changed:\n%s\nwas\n%s", name, term.name, got, was)
				}
			}
		}
	})

	t.Run("arguments and English", func(t *testing.T) {
		h := fakeInstallHost(t, published...)
		for _, c := range scripts {
			in := newInstall(t)
			in.lang = "en"
			r := in.paste(t, h, c, c.line(d, h, false, "nightly", "--no-path"))
			if !said(r, in.words(t, c).Say("install.channel", "channel", "nightly")) {
				t.Errorf("%s: %q %q", c.name, r.Stdout, r.Stderr)
			}
			if _, err := os.Stat(in.user); err == nil {
				t.Errorf("%s: installed", c.name)
			}
		}
	})

	t.Run("lang git bash", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("Git Bash")
		}
		windows := words.Match(platform.SystemLanguage(os.Getenv))
		other := map[string]string{"es": "en_US.UTF-8", "en": "es_AR.UTF-8"}[windows]
		h := fakeInstallHost(t, published...)
		for _, c := range scripts {
			if c.ps {
				continue
			}
			// no variable, and one that says another language than Windows
			for _, tag := range []string{"", other} {
				in := newInstall(t)
				env := in.env(h)
				env["LC_ALL"], env["LC_MESSAGES"], env["LANG"] = "", "", tag
				r := runProgram(t, in.home, env, "", c.argv(t, c.line(d, h, false, "--no-path"))...)
				ok(t, r)
				say := words.New(windows).Say
				for _, text := range []string{
					say("install.downloading", "version", "3.0.0"),
					say("update.setup.done", "version", "3.0.0", "channel", "stable", "folder", filepath.Join(in.user, "shell")),
				} {
					if !said(r, text) {
						t.Errorf("%s, LANG=%q: want %q in %q %q", c.name, tag, text, r.Stdout, r.Stderr)
					}
				}
			}
		}
	})

	t.Run("a cut script does nothing", func(t *testing.T) {
		for _, name := range []string{"nxy.sh", "nxy.ps1"} {
			b, err := os.ReadFile(filepath.Join(repoRoot(t), "install", name))
			if err != nil {
				t.Fatal(err)
			}
			whole := strings.TrimRight(string(b), "\n")
			cut := filepath.Join(t.TempDir(), name)
			// without its last line, and without the last character
			for _, part := range []string{whole[:strings.LastIndex(whole, "\n")+1], whole[:len(whole)-1]} {
				if err := os.WriteFile(cut, []byte(part), 0o644); err != nil {
					t.Fatal(err)
				}
				for _, sh := range shells(t) {
					if sh.PS != (name == "nxy.ps1") {
						continue
					}
					line := ". '" + filepath.ToSlash(cut) + "'"
					if sh.PS {
						line = "iex ([IO.File]::ReadAllText('" + cut + "'))"
					}
					h := fakeInstallHost(t, published...)
					in := newInstall(t)
					r := runProgram(t, in.home, in.env(h), "", append(append([]string{}, sh.Argv...), line)...)
					if r.Code == 0 || said(r, "3.0.0") {
						t.Errorf("%s cut ran in %s: code=%d %q %q", name, sh.Name, r.Code, r.Stdout, r.Stderr)
					}
					if _, err := os.Stat(in.user); err == nil {
						t.Errorf("%s cut installed in %s", name, sh.Name)
					}
				}
			}
		}
	})

	t.Run("PowerShell keeps the console and no variables", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("PowerShell of Windows")
		}
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		h := fakeInstallHost(t)
		for _, name := range []string{"powershell", "pwsh"} {
			program, err := exec.LookPath(name)
			if err != nil {
				continue
			}
			in := newInstall(t)
			env := in.env(h)
			env["NXY_UPDATE_URL"] = gone.URL
			line := `$ProgressPreference='Continue'; $before=(Get-Variable).Name; ` +
				`try { irm ` + h.server.URL + `/main/install/nxy.ps1 | iex } catch { }; ` +
				`$new=(Get-Variable).Name | Where-Object { $_ -notin $before -and $_ -notin 'before', '_', 'PSItem' }; ` +
				`"alive new=$new eap=$ErrorActionPreference progress=$ProgressPreference"`
			r := runProgram(t, in.home, env, "", program, "-NoProfile", "-NonInteractive", "-Command", line)
			if !strings.Contains(r.Stdout, "alive new= eap=Continue progress=Continue") {
				t.Errorf("%s: %q %q", name, r.Stdout, r.Stderr)
			}
		}
	})

	t.Run("beside the plugin", func(t *testing.T) {
		h := fakeInstallHost(t, published...)
		c := all[0]
		for _, before := range []bool{true, false} {
			in := newInstall(t)
			if before {
				installPlugin(t, in.user, fake, "2.9.0")
			}
			var was string
			if before {
				was = tree(t, filepath.Join(in.user, "bin"))
			}
			ok(t, in.paste(t, h, c, c.line(d, h, false, "--no-path")))
			if before {
				if got := tree(t, filepath.Join(in.user, "bin")); got != was {
					t.Errorf("the plugin changed:\n%s\nwas\n%s", got, was)
				}
			} else {
				installPlugin(t, in.user, fake, "2.9.0")
			}
			runs(t, in.user, "3.0.0")
		}
		in := newInstall(t)
		ok(t, in.paste(t, h, c, c.line(d, h, false, "--no-path")))
		runs(t, in.user, "3.0.0")
	})

	// It changes the PATH of who runs it: only where that is thrown away.
	t.Run("a new terminal", func(t *testing.T) {
		if os.Getenv("NXY_INSTALL_REAL") == "" {
			t.Skip("NXY_INSTALL_REAL=1 changes the PATH")
		}
		h := fakeInstallHost(t, published...)
		for _, c := range scripts {
			in := newInstall(t)
			folder := filepath.Join(in.user, "shell", "bin")
			t.Cleanup(func() {
				tools.RunPlan(setup.ShellPathPlan(setup.ShellPathOpts{Platform: jsPlatform(runtime.GOOS), Dir: folder, Home: in.home, Remove: true}))
			})
			ok(t, in.paste(t, h, c, c.line(d, h, false)))
			installedState(t, in.user, "stable", "3.0.0", "")
			for name, typed := range newTerminals(t, in) {
				env := in.env(h)
				for k, v := range typed.env {
					env[k] = v
				}
				type_ := func(line string) result {
					return runProgram(t, in.home, env, "", append(append([]string{}, typed.argv...), line)...)
				}
				if r := type_("nxy version"); r.Code != 0 || strings.TrimSpace(r.Stdout) != "3.0.0" {
					t.Errorf("%s after %s: nxy version: %d %q %q", name, c.name, r.Code, r.Stdout, r.Stderr)
				}
				if r := type_("nxy shell --help --lang es"); r.Code != 0 || !strings.Contains(r.Stdout, "uso: nxy shell") {
					t.Errorf("%s after %s: nxy shell: %d %q %q", name, c.name, r.Code, r.Stdout, r.Stderr)
				}
				if r := type_("nxy update --lang es"); r.Code != 0 || !said(r, words.New("es").Say("update.latest")) {
					t.Errorf("%s after %s: nxy update: %d %q %q", name, c.name, r.Code, r.Stdout, r.Stderr)
				}
			}
		}
	})
}

// newTerminal is a terminal opened after installing: the line goes after argv.
type newTerminal struct {
	argv []string
	env  map[string]string
}

// newTerminals are those of this system, with the PATH they would start with.
func newTerminals(t *testing.T, in installRun) map[string]newTerminal {
	t.Helper()
	out := map[string]newTerminal{}
	if runtime.GOOS != "windows" {
		env := map[string]string{"PATH": "/usr/local/bin:/usr/bin:/bin"}
		out["bash of a login"] = newTerminal{[]string{"bash", "-lc"}, env}
		out["bash"] = newTerminal{[]string{"bash", "-ic"}, env}
		out["sh of a login"] = newTerminal{[]string{"sh", "-lc"}, env}
		return out
	}
	b, err := exec.Command("powershell", "-NoProfile", "-Command",
		`[Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User')`).Output()
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"Path": strings.TrimSpace(string(b))}
	for _, sh := range shells(t) {
		out[sh.Name] = newTerminal{sh.Argv, env}
	}
	out["cmd"] = newTerminal{[]string{"cmd.exe", "/d", "/c"}, env}
	return out
}
