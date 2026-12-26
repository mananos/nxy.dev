package shell

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// cancelWithin is how long leaving waits for an install under way to clean up.
const cancelWithin = 10 * time.Second

// installs is what is installed or downloaded, one of each at a time, and the
// new version there is to tell of.
type installs struct {
	installing  string         // the provider whose missing part is being installed, if one is
	downloading string         // the version being downloaded, if one is
	newer       string         // a new version to tell of, until a message is sent
	under       sync.WaitGroup // the install under way
	stale       atomic.Bool    // something was installed that the engine has not loaded
}

// install starts that of what provider was missing, unless one is under way.
// done is to be called, apart, when it has cleaned up.
func (i *installs) install(provider string) (done func(), ok bool) {
	if i.installing != "" {
		return nil, false
	}
	i.installing = provider
	i.under.Add(1)
	return i.under.Done, true
}

// installed ends the install, and gives the provider it was of. Without err the
// engine has something to load.
func (i *installs) installed(err error) (provider string) {
	provider, i.installing = i.installing, ""
	if err == nil {
		i.stale.Store(true)
	}
	return provider
}

// download starts that of version, unless one is under way.
func (i *installs) download(version string) bool {
	if i.downloading != "" {
		return false
	}
	i.downloading = version
	return true
}

// downloaded ends the download.
func (i *installs) downloaded() { i.downloading = "" }

// ongoing is what is told of the install or the download under way, empty
// without one.
func (i *installs) ongoing(said *words.Words) string {
	switch {
	case i.installing != "":
		return said.Say("shell.supply.installing", "provider", i.installing)
	case i.downloading != "":
		return said.Say("shell.update.downloading", "version", i.downloading)
	}
	return ""
}

// reload is what has to run, apart, before asking the engine about its providers:
// it launches it again if something was installed that it has not loaded. A
// launch that fails is tried again the next time.
func (i *installs) reload(restart func() error) func() error {
	return func() error {
		if !i.stale.CompareAndSwap(true, false) {
			return nil
		}
		err := restart()
		if err != nil {
			i.stale.Store(true)
		}
		return err
	}
}

// wait waits, once cancelled, for an install under way to clean up, but no
// longer than within.
func (i *installs) wait(within time.Duration) {
	done := make(chan struct{})
	go func() {
		i.under.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(within):
	}
}
