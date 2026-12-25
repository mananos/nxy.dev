package update

import (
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

// news is the last time the shell asked, and the highest version found then or
// before for that channel.
type news struct {
	Day     string `json:"day"`
	Channel string `json:"channel"`
	Version string `json:"version,omitempty"`
}

// News is the version of the channel of the shell in dir that is higher than
// inUse, or empty. It asks at most once a day, and notes it before asking, so
// that a try that fails counts too. Whatever fails says nothing, and nothing is
// ever installed.
func (s Source) News(ctx context.Context, dir, inUse string, now time.Time) string {
	n, ask, err := noteTry(dir, now.Format(time.DateOnly))
	if err != nil {
		return ""
	}
	if ask {
		if releases, err := s.Releases(ctx); err == nil {
			latest, _ := Latest(releases, n.Channel)
			n.Version = latest.Version
			if unlock, err := lockShell(dir); err == nil {
				_ = n.write(dir) // if not, it is asked again tomorrow
				unlock()
			}
		}
	}
	if !isVersion(n.Version) || version.Compare(n.Version, inUse) <= 0 {
		return ""
	}
	return n.Version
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
	var n news
	if b, err := os.ReadFile(filepath.Join(dir, newsName)); err == nil && json.Unmarshal(b, &n) != nil {
		n = news{} // a broken one is as if there were none
	}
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
