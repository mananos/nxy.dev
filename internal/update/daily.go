package update

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/platform"
	"github.com/mananos/nxy.dev/v2/internal/version"
)

// newsName is the file of an installed shell with what was last asked about new
// versions.
const newsName = "news.json"

// news is the last time the shell asked, the highest version found then or
// before for that channel and the last final one, and the one already told for
// the plugin.
type news struct {
	Day     string `json:"day"`
	Channel string `json:"channel"`
	Version string `json:"version,omitempty"`
	Stable  string `json:"stable,omitempty"` // of any release, also one without shell
	Told    string `json:"told,omitempty"`
}

// News is the version of the channel of the shell in dir that is higher than
// inUse, or empty. Whatever fails says nothing, and nothing is ever installed.
func (s Source) News(ctx context.Context, dir, inUse string, now time.Time) string {
	n, err := s.daily(ctx, dir, now)
	if err != nil || !isVersion(n.Version) || version.Compare(n.Version, inUse) <= 0 {
		return ""
	}
	return n.Version
}

// PluginNews is the last stable version, when it solves that the plugin is older
// than needed, or empty. Each one is given once: it is noted as told before, and
// if it cannot be noted nothing is given.
func (s Source) PluginNews(ctx context.Context, dir, plugin, needed string, now time.Time) string {
	n, err := s.daily(ctx, dir, now)
	if err != nil || !isVersion(plugin) || version.Compare(plugin, needed) >= 0 ||
		!version.Stable(n.Stable) || version.Compare(n.Stable, needed) < 0 {
		return ""
	}
	unlock, err := lockShell(dir)
	if err != nil {
		return ""
	}
	defer unlock()
	kept := readNews(dir)
	if version.Compare(n.Stable, kept.Told) <= 0 {
		return ""
	}
	kept.Told = n.Stable
	if kept.write(dir) != nil {
		return ""
	}
	return n.Stable
}

// daily is what is known of the releases for the shell in dir. It asks at most
// once a day, and notes it before asking, so that a try that fails counts too.
func (s Source) daily(ctx context.Context, dir string, now time.Time) (news, error) {
	n, ask, err := noteTry(dir, now.Format(time.DateOnly))
	if err != nil || !ask {
		return n, err
	}
	releases, err := s.Releases(ctx)
	if err != nil {
		return n, nil // what was found before still holds
	}
	latest, _ := Latest(releases, n.Channel)
	n.Version, n.Stable = latest.Version, ""
	for _, r := range releases {
		if version.Stable(r.Version) && (n.Stable == "" || version.Compare(r.Version, n.Stable) > 0) {
			n.Stable = r.Version
		}
	}
	if unlock, err := lockShell(dir); err == nil {
		n.Told = readNews(dir).Told // another shell may have told it meanwhile
		_ = n.write(dir)            // if not, it is asked again tomorrow
		unlock()
	}
	return n, nil
}

// Found is the highest version of the channel of the shell in dir that was found
// the last times it asked, or empty. It does not ask nor write.
func Found(dir string) string {
	state, err := ReadState(dir)
	n := readNews(dir)
	if err != nil || n.Channel != cmp.Or(state.Channel, Stable) || !isVersion(n.Version) {
		return ""
	}
	return n.Version
}

// readNews gives what was noted in dir; a broken file is as if there were none.
func readNews(dir string) news {
	var n news
	if b, err := os.ReadFile(filepath.Join(dir, newsName)); err != nil || json.Unmarshal(b, &n) != nil {
		return news{}
	}
	return n
}

// noteTry gives what is known of the channel of dir, and whether today it is to
// be asked, which is noted first.
func noteTry(dir, today string) (news, bool, error) {
	unlock, err := lockShell(dir)
	if err != nil {
		return news{}, false, err
	}
	defer unlock()
	state, err := ReadState(dir)
	if err != nil {
		return news{}, false, err
	}
	channel := state.Channel
	if channel == "" {
		channel = Stable
	}
	n := readNews(dir)
	if n.Channel != channel {
		n.Version = "" // it was found for another one
	}
	if n.Day == today {
		return n, false, nil
	}
	n.Day, n.Channel = today, channel
	return n, true, n.write(dir)
}

func (n news) write(dir string) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(filepath.Join(dir, newsName), b)
}
