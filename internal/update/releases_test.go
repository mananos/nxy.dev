package update

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

func serve(t *testing.T, h http.HandlerFunc) Source {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return Source{Origin: s.URL, OS: "linux", Arch: "amd64"}
}

func reply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }
}

const listed = `[
 {"tag_name":"v3.1.0-beta.1","html_url":"https://x/3.1.0-beta.1","body":"new","assets":[
   {"name":"nxy_3.1.0-beta.1_linux_amd64","browser_download_url":"https://x/bin"},
   {"name":"checksums.txt","browser_download_url":"https://x/sums"}]},
 {"tag_name":"v3.2.0","draft":true,"assets":[{"name":"nxy_3.2.0_linux_amd64","browser_download_url":"https://x/d"}]},
 {"tag_name":"nightly","assets":[{"name":"nxy_nightly_linux_amd64","browser_download_url":"https://x/n"}]},
 {"tag_name":"v3.0.1","assets":[{"name":"nxy_3.0.1_windows_amd64.exe","browser_download_url":"https://x/w"}]},
 {"tag_name":"v3.0.0","html_url":"https://x/3.0.0","body":null,"assets":[{"name":"nxy_3.0.0_linux_amd64","browser_download_url":"https://x/300"}]}
]`

func TestReleases(t *testing.T) {
	var got []*http.Request
	src := serve(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r)
		io.WriteString(w, listed)
	})
	src.Origin = strings.Replace(src.Origin, "http://", "http://someone:secret@", 1)

	list, err := src.Releases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Release{
		{Version: "3.1.0-beta.1", Page: "https://x/3.1.0-beta.1", Notes: "new", Asset: "nxy_3.1.0-beta.1_linux_amd64", Binary: "https://x/bin", Sums: "https://x/sums"},
		{Version: "3.0.0", Page: "https://x/3.0.0", Asset: "nxy_3.0.0_linux_amd64", Binary: "https://x/300"},
	}
	if !reflect.DeepEqual(list, want) {
		t.Errorf("releases:\n%+v\nwant\n%+v", list, want)
	}
	if len(got) != 1 {
		t.Fatalf("requests: %d", len(got))
	}
	r := got[0]
	if r.Method != http.MethodGet || r.URL.RequestURI() != "/repos/mananos/nxy.dev/releases?per_page=100" || r.ContentLength != 0 {
		t.Errorf("request: %s %s, body of %d", r.Method, r.URL.RequestURI(), r.ContentLength)
	}
	var names []string
	for name := range r.Header {
		names = append(names, name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"Accept", "Accept-Encoding", "User-Agent"}) {
		t.Errorf("headers: %v", r.Header)
	}
	if ua := r.Header.Get("User-Agent"); ua != "nxy" {
		t.Errorf("agent: %q", ua)
	}

	windows := serve(t, reply(listed))
	windows.OS = "windows"
	list, err = windows.Releases(context.Background())
	if err != nil || len(list) != 1 || list[0].Version != "3.0.1" {
		t.Errorf("windows: %+v, %v", list, err)
	}

	failures := map[string]struct {
		key string
		h   http.HandlerFunc
	}{
		"limit 403": {"update.limit", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		}},
		"limit 429": {"update.limit", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }},
		"forbidden": {"update.reply", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }},
		"server":    {"update.reply", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }},
		"broken":    {"update.reply", reply(`[{"tag_name":`)},
		"huge":      {"update.reply", reply("[" + strings.Repeat(" ", maxReply) + "]")},
		"cut": {"update.offline", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "[")
		}},
	}
	for name, f := range failures {
		list, err := serve(t, f.h).Releases(context.Background())
		if !errors.Is(err, words.NewFault(f.key)) || list != nil {
			t.Errorf("%s: %v, %v; want %s", name, list, err, f.key)
		}
		for _, lang := range []string{"es", "en"} {
			if said := words.New(lang).Error(err); strings.Contains(said, "update.") || strings.Contains(said, "{") {
				t.Errorf("%s in %s: %q", name, lang, said)
			}
		}
	}

	closed := httptest.NewServer(reply(listed))
	closed.Close()
	if _, err := (Source{Origin: closed.URL}).Releases(context.Background()); !errors.Is(err, words.NewFault("update.offline")) {
		t.Errorf("no network: %v", err)
	}

	release := make(chan struct{})
	slow := serve(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) }) // runs before the server is closed
	slow.Timeout = 50 * time.Millisecond
	if _, err := slow.Releases(context.Background()); !errors.Is(err, words.NewFault("update.offline")) {
		t.Errorf("slow: %v", err)
	}

	plain := 0
	insecure := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plain++
		io.WriteString(w, listed)
	}))
	defer insecure.Close()
	secure := httptest.NewTLSServer(http.RedirectHandler(insecure.URL, http.StatusFound))
	defer secure.Close()
	down := Source{Origin: secure.URL, Transport: secure.Client().Transport}
	if _, err := down.Releases(context.Background()); err == nil || plain != 0 {
		t.Errorf("https to http: %v, %d requests in the clear", err, plain)
	}

	t.Setenv("NXY_UPDATE_URL", "http://127.0.0.1:1")
	if o := FromEnv().Origin; o != "http://127.0.0.1:1" {
		t.Errorf("origin of the environment: %q", o)
	}
}

func TestLatest(t *testing.T) {
	list := func(versions ...string) []Release {
		var out []Release
		for _, v := range versions {
			out = append(out, Release{Version: v, Page: "page " + v, Notes: "notes " + v})
		}
		return out
	}
	all := list("3.0.0", "3.1.0-beta.10", "2.9.0", "3.1.0-beta.2", "3.0.1", "2.8.0")
	cases := []struct {
		name, channel, want string
		list                []Release
	}{
		{"no channel chosen", "", "3.0.1", all},
		{"stable", Stable, "3.0.1", all},
		{"unknown channel", "nightly", "3.0.1", all},
		{"beta", Beta, "3.1.0-beta.10", all},
		{"rc over beta", Beta, "3.1.0-rc.1", list("3.1.0-rc.1", "3.1.0-beta.9")},
		{"final over rc", Beta, "3.1.0", list("3.1.0-rc.1", "3.1.0", "3.1.0-beta.9")},
		{"stable skips rc", Stable, "3.0.0", list("3.1.0-rc.1", "3.0.0")},
		{"only betas", Stable, "", list("3.0.0-beta.1", "2.9.0")},
		{"only old ones", Beta, "", list("2.9.0", "2.9.0-rc.1", "2.0.0")},
		{"nothing", Beta, "", nil},
	}
	for _, c := range cases {
		got, ok := Latest(c.list, c.channel)
		if got.Version != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, %v; want %q", c.name, got.Version, ok, c.want)
		}
	}

	versions := func(notes []Note) []string {
		var out []string
		for _, n := range notes {
			out = append(out, n.Version)
		}
		return out
	}
	notes := []struct {
		name, current, offered, channel string
		want                            []string
	}{
		{"stable", "2.9.0", "3.0.1", Stable, []string{"3.0.1", "3.0.0"}},
		{"beta", "3.0.0", "3.1.0-beta.10", Beta, []string{"3.1.0-beta.10", "3.1.0-beta.2", "3.0.1"}},
		{"same", "3.0.1", "3.0.1", Stable, nil},
		{"back to stable", "3.1.0-beta.2", "3.0.1", Stable, nil},
	}
	for _, c := range notes {
		if got := versions(Notes(all, c.current, c.offered, c.channel)); !slices.Equal(got, c.want) {
			t.Errorf("notes, %s: %v, want %v", c.name, got, c.want)
		}
	}

	got := Notes([]Release{
		{Version: "3.0.0", Page: "page 3.0.0", Notes: " \r\n "},
		{Version: "3.0.1", Page: "page 3.0.1", Notes: "one\r\ntwo\x1b[2J\n"},
	}, "2.9.0", "3.0.1", Stable)
	want := []Note{{Version: "3.0.1", Text: "one\ntwo[2J"}, {Version: "3.0.0", Link: "page 3.0.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("notes: %+v, want %+v", got, want)
	}
}
