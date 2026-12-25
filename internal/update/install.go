package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

const (
	downloadTimeout = 10 * time.Minute
	runTimeout      = 30 * time.Second
	maxBinary       = 256 << 20
	maxSums         = 1 << 20
)

// Install puts r in use in the shell of dir: it downloads its binary, checks
// its sum and that it runs, and only then writes the state. A binary that is
// already there and right is not downloaded again. Whatever fails leaves the
// version in use and the previous one as they were.
func (s Source) Install(ctx context.Context, dir string, r Release, channel string) (State, error) {
	unlock, err := lockShell(dir)
	if err != nil {
		return State{}, err
	}
	defer unlock()
	removeDead(dir)
	old, err := ReadState(dir)
	if err != nil {
		return State{}, err
	}
	if err := s.place(ctx, dir, r); err != nil {
		return old, err
	}
	next := old.with(channel, r.Version, starts(ctx, dir))
	if err := next.write(dir); err != nil {
		return old, err
	}
	prune(dir, next)
	return next, nil
}

// place leaves the checked binary of r in its folder of dir.
func (s Source) place(ctx context.Context, dir string, r Release) (err error) {
	want, err := s.sum(ctx, r)
	if err != nil {
		return err
	}
	name := exeName(s.system())
	folder := filepath.Join(dir, r.Version)
	path := filepath.Join(folder, name)
	if sumOf(path) == want {
		return runs(ctx, path)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return words.NewFault("update.save").Because(err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(folder) // only if nothing is left in it
		}
	}()
	// It ends as the program does: Windows runs nothing else.
	tmp, err := os.CreateTemp(folder, "*.tmp"+filepath.Ext(name))
	if err != nil {
		return words.NewFault("update.save").Because(err)
	}
	defer os.Remove(tmp.Name()) // gone already once renamed
	sum := sha256.New()
	err = s.fetch(ctx, r.Binary, io.MultiWriter(tmp, sum), maxBinary)
	if closed := tmp.Close(); err == nil && closed != nil {
		err = words.NewFault("update.save").Because(closed)
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != want {
		return words.NewFault("update.sum")
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return words.NewFault("update.save").Because(err)
	}
	if err := runs(ctx, tmp.Name()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return words.NewFault("update.save").Because(err)
	}
	return nil
}

// sum is the checksum the release gives for its binary. It comes from the same
// release as the binary: it catches corruption, not a release tampered with.
func (s Source) sum(ctx context.Context, r Release) (string, error) {
	if r.Sums == "" {
		return "", words.NewFault("update.sum")
	}
	var list strings.Builder
	if err := s.fetch(ctx, r.Sums, &list, maxSums); err != nil {
		return "", err
	}
	for line := range strings.Lines(list.String()) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == r.Asset {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", words.NewFault("update.sum")
}

// fetch copies what is at address, whole, sending nothing of who asks.
func (s Source) fetch(ctx context.Context, address string, into io.Writer, max int64) error {
	u, err := url.Parse(address)
	if err != nil {
		return cutBy(err)
	}
	u.User = nil // it would be sent as a credential
	limit := s.Timeout
	if limit == 0 {
		limit = downloadTimeout
	}
	client := &http.Client{Timeout: limit, Transport: s.Transport, CheckRedirect: safeRedirect}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return cutBy(err)
	}
	req.Header.Set("User-Agent", agent)
	res, err := client.Do(req)
	if err != nil {
		return cutBy(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return cutBy(fmt.Errorf("HTTP %d", res.StatusCode))
	}
	n, err := io.Copy(into, io.LimitReader(res.Body, max+1))
	if err != nil {
		return cutBy(err)
	}
	if n > max {
		return cutBy(fmt.Errorf("> %d", max))
	}
	return nil
}

// cutBy is a download that did not end, because of err.
func cutBy(err error) error { return words.NewFault("update.cut").Because(err) }

// system is the one whose binaries are installed.
func (s Source) system() string {
	if s.OS != "" {
		return s.OS
	}
	return runtime.GOOS
}

// sumOf is the checksum of a file; empty when it cannot be read.
func sumOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return ""
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// runs checks that the program starts and tells its version.
func runs(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return words.NewFault("update.run").Because(err)
	}
	return nil
}

// starts says of a version of dir whether its program is there and runs. A
// cancelled ctx does not make it a broken one.
func starts(ctx context.Context, dir string) func(string) bool {
	return func(v string) bool {
		return installed(dir, v) && runs(context.WithoutCancel(ctx), filepath.Join(dir, v, exeName(runtime.GOOS))) == nil
	}
}

// removeDead deletes the temporaries of runs that died. Whoever holds the lock
// is the only one writing, so every one is dead.
func removeDead(dir string) {
	for _, pattern := range []string{"*.tmp", filepath.Join("*", "*.tmp"), filepath.Join("*", "*.tmp.exe")} {
		found, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, path := range found {
			if folder := filepath.Dir(path); folder == filepath.Clean(dir) || isVersion(filepath.Base(folder)) {
				_ = os.Remove(path)
			}
		}
	}
}

// prune deletes the versions that are neither in use nor the previous one. One
// that is running may stay: Windows does not delete it.
func prune(dir string, s State) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if v := e.Name(); e.IsDir() && isVersion(v) && v != s.Current && v != s.Previous {
			_ = os.RemoveAll(filepath.Join(dir, v))
		}
	}
}
