package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/version"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	origin   = "https://api.github.com"
	listPath = "/repos/mananos/nxy.dev/releases?per_page=100"
	agent    = "nxy" // without the version: the request says nothing of who asks
	timeout  = 15 * time.Second
	maxReply = 8 << 20
)

// Release is a published version that has a binary for this system.
type Release struct {
	Version string // without the v of the tag
	Page    string // address of the release, to be read
	Notes   string // what changes, as it was published
	Asset   string // name of the binary
	Binary  string // address of the binary
	Sums    string // address of the checksums; empty when it has none
}

// Source is where the releases are asked for. The zero value is GitHub, for
// this system.
type Source struct {
	Origin    string // scheme and host
	OS, Arch  string
	Timeout   time.Duration
	Transport http.RoundTripper
}

// FromEnv is the Source of this run: NXY_UPDATE_URL changes its origin.
func FromEnv() Source { return Source{Origin: os.Getenv("NXY_UPDATE_URL")} }

// Releases lists the published versions that can be installed here, with a
// single GET that sends no credentials and no data. Drafts, tags that are not
// versions and releases without the binary of this system are left out.
func (s Source) Releases(ctx context.Context) ([]Release, error) {
	body, err := s.get(ctx)
	if err != nil {
		return nil, err
	}
	var listed []struct {
		Tag    string `json:"tag_name"`
		Page   string `json:"html_url"`
		Notes  string `json:"body"`
		Draft  bool   `json:"draft"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		return nil, words.NewFault("update.reply").Because(err)
	}
	system, arch := s.OS, s.Arch
	if system == "" {
		system = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	var releases []Release
	for _, l := range listed {
		v := strings.TrimPrefix(l.Tag, "v")
		if l.Draft || version.Compare(v, "0.0.0-beta.0") < 0 {
			continue
		}
		r := Release{Version: v, Page: l.Page, Notes: l.Notes, Asset: "nxy_" + v + "_" + system + "_" + arch}
		if system == "windows" {
			r.Asset += ".exe"
		}
		for _, a := range l.Assets {
			switch a.Name {
			case r.Asset:
				r.Binary = a.URL
			case "checksums.txt":
				r.Sums = a.URL
			}
		}
		if r.Binary != "" {
			releases = append(releases, r)
		}
	}
	return releases, nil
}

// get is the reply to the list of releases, within a time and a size.
func (s Source) get(ctx context.Context) ([]byte, error) {
	base := s.Origin
	if base == "" {
		base = origin
	}
	u, err := url.Parse(strings.TrimSuffix(base, "/") + listPath)
	if err != nil {
		return nil, words.NewFault("update.offline").Because(err)
	}
	u.User = nil // it would be sent as a credential
	limit := s.Timeout
	if limit == 0 {
		limit = timeout
	}
	client := &http.Client{Timeout: limit, Transport: s.Transport, CheckRedirect: safeRedirect}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, words.NewFault("update.offline").Because(err)
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := client.Do(req)
	if err != nil {
		return nil, words.NewFault("update.offline").Because(err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusTooManyRequests,
		res.StatusCode == http.StatusForbidden && (res.Header.Get("X-RateLimit-Remaining") == "0" || res.Header.Get("Retry-After") != ""):
		return nil, words.NewFault("update.limit")
	case res.StatusCode != http.StatusOK:
		return nil, words.NewFault("update.reply").Because(fmt.Errorf("HTTP %d", res.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
	if err != nil {
		return nil, words.NewFault("update.offline").Because(err)
	}
	if len(body) > maxReply {
		return nil, words.NewFault("update.reply").Because(fmt.Errorf("> %d", maxReply))
	}
	return body, nil
}

// safeRedirect never goes from https down to http, and says nothing of where
// the request comes from.
func safeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New(req.URL.Redacted())
	}
	req.Header.Del("Referer")
	return nil
}
