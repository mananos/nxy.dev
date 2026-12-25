// Package download gets a file over HTTP, within a time and a size, saying
// nothing of who asks.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Options say how to ask. The zero Transport is the one of the system.
type Options struct {
	Timeout   time.Duration
	Transport http.RoundTripper
}

// Get copies what is at address, whole, into into. It sends no credentials and
// no Referer, and refuses more than max bytes.
func Get(ctx context.Context, o Options, address string, into io.Writer, max int64) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	u.User = nil // it would be sent as a credential
	client := &http.Client{Timeout: o.Timeout, Transport: o.Transport, CheckRedirect: SafeRedirect}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "nxy") // without the version
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	n, err := io.Copy(into, io.LimitReader(res.Body, max+1))
	if err != nil {
		return err
	}
	if n > max {
		return fmt.Errorf("> %d", max)
	}
	return nil
}

// SafeRedirect never goes from https down to http, and says nothing of where
// the request comes from.
func SafeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New(req.URL.Redacted())
	}
	req.Header.Del("Referer")
	return nil
}
