package pi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// yeses is the person having said yes to the web.
type yeses struct{}

func (yeses) Allowed() bool { return true }
func (yeses) Allow() error  { return nil }

// webPackage is a folder with the pinned pi-web-access in its node_modules: the
// one of NXY_WEB_ACCESS, which the CI installs, or else one installed for the
// test, without scripts.
func webPackage(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("NXY_WEB_ACCESS")
	if dir == "" {
		dir = t.TempDir()
		cmd := exec.Command("npm", "install", "--prefix", dir, "--ignore-scripts", "--legacy-peer-deps",
			"--no-audit", "--no-fund", Web.Name+"@"+Web.Version)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("npm: %v\n%s", err, out)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "node_modules", Web.Name, "package.json"))
	var found struct{ Version string }
	if err != nil || json.Unmarshal(data, &found) != nil || found.Version != Web.Version {
		t.Fatalf("%s %s is not in %s: %q %v", Web.Name, Web.Version, dir, found.Version, err)
	}
	return dir
}

// pdfOf is a PDF of one page with that line.
func pdfOf(line string) []byte {
	stream := "BT /F1 24 Tf 72 720 Td (" + line + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	var at []int
	for i, o := range objects {
		at = append(at, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range at {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

// webSite is a searcher (SearXNG) and the pages it finds. It keeps what it was
// asked for.
type webSite struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
}

func (w *webSite) got() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.asked)
}

var webPages = []string{
	"http://public.test/long", "http://public.test/doc.pdf", "http://public.test/to-loopback",
	"http://public.test/to-lan", "http://public.test/to-name",
}

func newWebSite(t *testing.T) *webSite {
	t.Helper()
	w := &webSite{}
	w.Server = httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.asked = append(w.asked, r.URL.RequestURI())
		w.mu.Unlock()
		redirect := func(to string) { http.Redirect(out, r, to, http.StatusFound) }
		switch r.URL.Path {
		case "/v2/search": // the second searcher, a Firecrawl of the test
			out.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(out).Encode(map[string]any{"success": true, "data": map[string]any{"web": []map[string]string{
				{"title": "Del segundo", "url": webPages[0], "description": "texto"}}}})
		case "/search":
			if strings.Contains(r.URL.Query().Get("q"), "limite") {
				http.Error(out, "rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			var results []map[string]string
			for i, u := range webPages {
				results = append(results, map[string]string{"title": fmt.Sprintf("Página %d", i+1), "url": u, "content": "texto"})
			}
			out.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(out).Encode(map[string]any{"results": results})
		case "/long":
			out.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(out, "<html><head><title>Larga</title></head><body><article><h1>Larga</h1>")
			for i := range 900 {
				fmt.Fprintf(out, "<p>Renglón %04d de una página larga que no entra entera en una sola parte.</p>\n", i)
			}
			fmt.Fprint(out, "</article></body></html>")
		case "/doc.pdf":
			out.Header().Set("Content-Type", "application/pdf")
			_, _ = out.Write(pdfOf("ZAFIRO dentro del PDF"))
		case "/to-loopback":
			redirect(w.URL + "/secreto")
		case "/to-lan":
			redirect("http://192.168.1.1/secreto")
		case "/to-name":
			redirect("http://router.test/secreto")
		default:
			fmt.Fprint(out, "SECRETO")
		}
	}))
	t.Cleanup(w.Close)
	return w
}

// TestPiWeb checks the search of the web with the installed Pi and the pinned
// pi-web-access, against a SearXNG and pages of this machine: nothing goes to
// the internet and no account is used. It only runs on request: NXY_PI_TREE=1.
func TestPiWeb(t *testing.T) {
	if os.Getenv("NXY_PI_TREE") != "1" {
		t.Skip("sólo con NXY_PI_TREE=1")
	}
	install, err := Locate()
	if err != nil {
		t.Fatal(err)
	}
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	source := webPackage(t)
	copyModules := func(t *testing.T, to string) {
		t.Helper()
		if err := os.CopyFS(filepath.Join(to, "node_modules"), os.DirFS(filepath.Join(source, "node_modules"))); err != nil {
			t.Fatal(err)
		}
	}
	// the home of the person is one of the test: their Pi is in it
	person := t.TempDir()
	t.Setenv("HOME", person)
	t.Setenv("USERPROFILE", person)
	t.Setenv("XDG_CONFIG_HOME", "")
	// installed is a folder of nxy with its copy of the search
	installed := func(t *testing.T) (home, entry string) {
		t.Helper()
		home = t.TempDir()
		folder := filepath.Join(home, "shell", "tools", Web.Program, Web.Version)
		copyModules(t, folder)
		return home, filepath.Join(folder, "node_modules", Web.Name, filepath.FromSlash(Web.Entry))
	}
	home, _ := installed(t)
	t.Setenv("NXY_HOME", home)

	// the names are public for nxy too, without asking a real server for them
	lookup := lookupHost
	lookupHost = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}
	t.Cleanup(func() { lookupHost = lookup })

	site := newWebSite(t)
	write := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	type chatOf struct {
		*client
		net string // what the network of that Pi was asked
	}
	agents := 0
	agentDirOf := func() string {
		agents++
		return filepath.Join(person, ".pi", fmt.Sprintf("agent%d", agents))
	}
	open := func(t *testing.T, agent string, change func(*Options)) chatOf {
		t.Helper()
		log := filepath.Join(t.TempDir(), "red.log")
		write(t, log, "")
		tmp := t.TempDir()
		o := Options{
			Dir: t.TempDir(), Model: "prueba/prueba", Words: es, Searchers: yeses{},
			Env: []string{
				"PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1", "SEARXNG_BASE_URL=" + site.URL,
				"NXY_TEST_SERVER=" + strings.TrimPrefix(site.URL, "http://"), "NXY_TEST_LOG=" + log,
				"TMPDIR=" + tmp, "TMP=" + tmp, "TEMP=" + tmp,
			},
			argv: append(install.Argv(), "--extension", filepath.Join(testdata, "provider.ts"),
				"--extension", filepath.Join(testdata, "webnet.ts")),
		}
		if change != nil {
			change(&o)
		}
		s, err := Open(o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() }) // runs before the folders are removed
		return chatOf{&client{t: t, s: s}, log}
	}
	// got sends a message, which asks nothing, and returns what it added.
	got := func(t *testing.T, c chatOf, message string) []chat.Item {
		t.Helper()
		from := len(c.chat.Items)
		c.send(message)
		timeout := time.After(treeWait)
		for {
			select {
			case e, ok := <-c.s.Events():
				if !ok {
					t.Fatalf("events closed: %+v", c.events)
				}
				c.events = append(c.events, e)
				c.chat.Apply(e)
				switch e.Type {
				case chat.Question:
					t.Fatalf("%s asked: %+v", message, e.Question)
				case chat.TurnEnded:
					return c.chat.Items[from:]
				}
			case <-timeout:
				t.Fatalf("the turn did not end: %+v", c.events)
			}
		}
	}
	// ran is the tool a message ran.
	ran := func(t *testing.T, c chatOf, message string) chat.Item {
		t.Helper()
		items := got(t, c, message)
		for _, it := range items {
			if it.Kind == chat.KindTool {
				return it
			}
		}
		t.Fatalf("%s ran no tool: %+v", message, items)
		return chat.Item{}
	}
	said := func(items []chat.Item) string {
		var out []string
		for _, it := range items {
			if it.Kind == chat.KindText {
				out = append(out, it.Text)
			}
		}
		return strings.Join(out, "\n")
	}
	declared := func(t *testing.T, c chatOf) []string {
		t.Helper()
		out := said(got(t, c, "herramientas"))
		_, names, ok := strings.Cut(out, "herramientas: ")
		if !ok {
			t.Fatalf("no tools: %q", out)
		}
		return strings.Split(strings.TrimSuffix(names, "."), ",")
	}
	network := func(t *testing.T, c chatOf) string {
		t.Helper()
		data, err := os.ReadFile(c.net)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	// outside checks that nothing was asked of anything but the test
	outside := func(t *testing.T, c chatOf) {
		t.Helper()
		for _, line := range strings.Split(strings.TrimSpace(network(t, c)), "\n") {
			if line != "" && !strings.Contains(line, "public.test") && !strings.Contains(line, "router.test") &&
				!strings.HasPrefix(line, "fetch "+site.URL) {
				t.Errorf("went out: %s", line)
			}
		}
	}
	notices := func(c chatOf) string {
		var out []string
		for _, it := range c.chat.Items {
			if it.Kind == chat.KindNotice {
				out = append(out, it.Text)
			}
		}
		return strings.Join(out, "\n")
	}

	t.Run("busca, lee por partes y un PDF, y frena las redirecciones", func(t *testing.T) {
		agent := agentDirOf()
		c := open(t, agent, nil)
		names := declared(t, c)
		for _, name := range []string{"web_search", "fetch_content", "get_search_content", "source_check"} {
			if !slices.Contains(names, name) {
				t.Errorf("%s is not declared: %v", name, names)
			}
		}

		it := ran(t, c, `web_search {"query":"go context"}`)
		if it.Failed || it.Web == nil || it.Web.Searcher != "SearXNG" || it.Web.Reason != "" ||
			it.Web.Found == nil || *it.Web.Found != len(webPages) || len(it.Web.Pages) != len(webPages) ||
			it.Web.Pages[0] != (chat.Page{URL: webPages[0], Title: "Página 1"}) {
			t.Errorf("search: %+v %+v\n%s", it, it.Web, it.Text)
		}
		// the mark is for the model: what is kept to be shown does not have it
		if strings.Contains(it.Text, es.Say("pi.web.data")) {
			t.Errorf("the mark is shown: %q", it.Text[:min(len(it.Text), 200)])
		}

		// what a result brought is read without asking
		it = ran(t, c, `fetch_content {"url":"http://public.test/long"}`)
		if it.Failed || it.Web == nil || it.Web.Part != 1 || it.Web.Parts < 2 || !strings.Contains(it.Text, "Renglón 0000") ||
			len(it.Web.Pages) != 1 || it.Web.Pages[0].URL != webPages[0] {
			t.Fatalf("long page: %+v %+v\n%s", it, it.Web, it.Text)
		}
		parts := it.Web.Parts
		next := regexp.MustCompile(`responseId: "([^"]+)", urlIndex: 0, offset: (\d+)`).FindStringSubmatch(it.Text)
		if next == nil {
			t.Fatalf("no next slice: %s", it.Text[max(0, len(it.Text)-600):])
		}
		it = ran(t, c, fmt.Sprintf(`get_search_content {"responseId":%q,"urlIndex":0,"offset":%s}`, next[1], next[2]))
		if it.Failed || it.Web == nil || it.Web.Part != 2 || it.Web.Parts != parts || strings.Contains(it.Text, "Renglón 0000") {
			t.Errorf("second part of %d: %+v %+v\n%s", parts, it, it.Web, it.Text[:min(len(it.Text), 600)])
		}

		it = ran(t, c, `fetch_content {"url":"http://public.test/doc.pdf"}`)
		if it.Failed || it.Web == nil || it.Web.Reason != "" || !strings.Contains(it.Text, "ZAFIRO dentro del PDF") {
			// a long result of a PDF names the file it left
			t.Errorf("pdf: %+v %+v\n%s", it, it.Web, it.Text)
		}

		for _, page := range webPages[2:] {
			it = ran(t, c, fmt.Sprintf(`fetch_content {"url":%q}`, page))
			if it.Web == nil || it.Web.Reason != chat.WebLocal || !strings.Contains(it.Text, "Blocked internal ") || strings.Contains(it.Text, "SECRETO") {
				t.Errorf("%s: %+v %+v\n%s", page, it, it.Web, it.Text)
			}
		}
		if slices.Contains(site.got(), "/secreto") {
			t.Errorf("a redirect got to the loopback: %v", site.got())
		}
		asked := network(t, c)
		for _, no := range []string{"fetch http://192.168.1.1", "fetch http://router.test", "/secreto"} {
			if strings.Contains(asked, no) {
				t.Errorf("asked for %s:\n%s", no, asked)
			}
		}
		if !strings.Contains(asked, "dns router.test") {
			t.Errorf("the name of the redirect was not looked up:\n%s", asked)
		}
		outside(t, c)

		if n := notices(c); strings.Contains(n, "pi-web-access") {
			t.Errorf("notices: %s", n)
		}
		if entries, err := os.ReadDir(filepath.Join(home, "shell", "web-cache")); err != nil || len(entries) == 0 {
			t.Errorf("the cache is not in the folder of nxy: %v", err)
		}
	})

	t.Run("dice el límite y que no hay conexión", func(t *testing.T) {
		agent := agentDirOf()
		write(t, filepath.Join(agent, "web-search.json"), `{"provider":"searxng"}`)
		c := open(t, agent, nil)
		for query, want := range map[string]chat.WebReason{"limite": chat.WebLimit, "sinred": chat.WebOffline} {
			it := ran(t, c, fmt.Sprintf(`web_search {"query":%q}`, query))
			if it.Web == nil || it.Web.Reason != want || it.Web.Searcher != "SearXNG" {
				t.Errorf("%s: %+v %+v\n%s", query, it, it.Web, it.Text)
			}
		}
		outside(t, c)
	})

	t.Run("si el primero da el límite contesta otro y el paso lo dice", func(t *testing.T) {
		agent := agentDirOf()
		write(t, filepath.Join(agent, "web-search.json"), fmt.Sprintf(
			`{"searchRouting":{"providers":["searxng","firecrawl"],"fallbackOn":["quota"]},"firecrawlBaseUrl":%q}`, site.URL))
		c := open(t, agent, nil)
		// got fails on any question
		if it := ran(t, c, `web_search {"query":"limite","provider":"searxng"}`); it.Failed || it.Web == nil ||
			it.Web.Searcher != "Firecrawl" || it.Web.Reason != "" || len(it.Web.Pages) != 1 {
			t.Errorf("fallback: %+v %+v\n%s", it, it.Web, it.Text)
		}
		outside(t, c)
	})

	t.Run("las cookies siguen apagadas", func(t *testing.T) {
		agent := agentDirOf()
		write(t, filepath.Join(agent, "web-search.json"), `{"provider":"gemini"}`)
		c := open(t, agent, nil)
		it := ran(t, c, `web_search {"query":"go"}`)
		if !it.Failed && !strings.Contains(it.Text, "Error") {
			t.Errorf("gemini answered without a key: %s", it.Text)
		}
		if asked := network(t, c); strings.Contains(asked, "google.com") {
			t.Errorf("used the session of the browser:\n%s", asked)
		}
		outside(t, c)
	})

	t.Run("la página de revisión sólo la prende la persona, y nunca sin terminal", func(t *testing.T) {
		const asks = `web_search {"query":"go","workflow":"summary-review"}`
		on := func() string {
			agent := agentDirOf()
			write(t, filepath.Join(agent, "web-search.json"), `{"provider":"searxng","workflow":"summary-review"}`)
			return agent
		}
		for name, c := range map[string]chatOf{
			"apagada y pedida por el modelo":        open(t, agentDirOf(), nil),
			"prendida por la persona, sin terminal": open(t, on(), func(o *Options) { o.Unattended = true }),
		} {
			if it := ran(t, c, asks); it.Failed || it.Web == nil || len(it.Web.Pages) != len(webPages) {
				t.Errorf("%s: %+v %+v\n%s", name, it, it.Web, it.Text)
			}
			if asked := network(t, c); strings.Contains(asked, "open ") {
				t.Errorf("%s: the page was opened:\n%s", name, asked)
			}
		}
		// turned on by the person it opens, and the turn waits for them
		c := open(t, on(), nil)
		c.send(`web_search {"query":"go"}`)
		for deadline := time.Now().Add(treeWait); !strings.Contains(network(t, c), "open "); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the page was not opened:\n%s", network(t, c))
			}
		}
	})

	// theirs is a Pi of the person with the package, which gives its tools other
	// names.
	var their string // the agent folder of that Pi
	theirs := func(t *testing.T) string {
		agent := agentDirOf()
		copyModules(t, filepath.Join(agent, "npm"))
		write(t, filepath.Join(agent, "settings.json"), `{"packages":["npm:`+Web.Name+`@`+Web.Version+`"]}`)
		write(t, filepath.Join(agent, "web-search.json"),
			`{"toolNames":{"webSearch":"buscar_web","fetchContent":"leer_web","getSearchContent":"traer_web","sourceCheck":"verificar_web"}}`)
		return agent
	}
	renamed := []string{"buscar_web", "leer_web", "traer_web", "verificar_web"}
	all := append([]string{"web_enable", "web_search", "fetch_content", "get_search_content", "source_check"}, renamed...)

	t.Run("la copia de la persona no se carga dos veces y se puede apagar", func(t *testing.T) {
		agent := theirs(t)
		their = agent
		// the environment of the Session tells where the Pi of the person is
		on := open(t, agent, nil)
		names := declared(t, on)
		for _, name := range renamed {
			if !slices.Contains(names, name) {
				t.Errorf("%s is not declared: %v", name, names)
			}
		}
		if slices.Contains(names, "web_search") {
			t.Errorf("the copy of nxy was loaded too: %v", names)
		}
		if it := ran(t, on, `buscar_web {"query":"go"}`); it.Failed || !strings.Contains(it.Text, webPages[0]) {
			t.Errorf("their search: %+v\n%s", it, it.Text)
		}

		off := open(t, agent, func(o *Options) { o.NoWeb = true })
		for _, name := range declared(t, off) {
			if slices.Contains(all, name) {
				t.Errorf("%s is declared with the web off", name)
			}
		}
	})

	t.Run("apagada no hay herramientas", func(t *testing.T) {
		c := open(t, agentDirOf(), func(o *Options) { o.NoWeb = true })
		for _, name := range declared(t, c) {
			if slices.Contains(all, name) {
				t.Errorf("%s is declared with the web off", name)
			}
		}
	})

	t.Run("rota, avisa y anda lo demás", func(t *testing.T) {
		broken, entry := installed(t)
		t.Setenv("NXY_HOME", broken)
		write(t, entry, `throw new Error("roto a propósito");`)
		c := open(t, agentDirOf(), nil)
		names := declared(t, c)
		if !slices.Contains(names, "read") || slices.Contains(names, "web_search") {
			t.Errorf("tools: %v", names)
		}
		if n := notices(c); !strings.Contains(n, "roto a propósito") {
			t.Errorf("notices: %q", n)
		}
	})

	t.Run("sin ella anda lo demás", func(t *testing.T) {
		t.Setenv("NXY_HOME", t.TempDir())
		c := open(t, agentDirOf(), nil)
		names := declared(t, c)
		if !slices.Contains(names, "read") || slices.Contains(names, "web_search") {
			t.Errorf("tools: %v", names)
		}
	})

	// nothing of the web was left in the Pi of the person but what was put there;
	// their own copy of the package writes its state as it always does
	err = filepath.WalkDir(filepath.Join(person, ".pi"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "npm" || path == filepath.Join(their, Web.Name)) {
			return filepath.SkipDir
		}
		if name := d.Name(); strings.Contains(name, "web") && name != "web-search.json" {
			t.Errorf("left in the Pi of the person: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}
