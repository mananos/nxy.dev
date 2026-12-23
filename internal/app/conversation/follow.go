package conversation

import (
	"cmp"
	"context"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/session"
)

// Follow gives the saved records numbered after from, 0 for all of them, and
// then the new ones, without gaps or repeats. Each follower goes at its own
// pace and holds back nobody. The channel is closed once the conversation is
// closed, or could not be saved, and everything was given, or when ctx is
// cancelled: a follower that stops reading has to cancel it. The events of the
// records must not be changed.
func (l *Live) Follow(ctx context.Context, from int) <-chan session.Record {
	out := make(chan session.Record)
	go func() {
		defer close(out)
		for {
			l.mu.Lock()
			i, found := slices.BinarySearchFunc(l.records, from, func(r session.Record, n int) int { return cmp.Compare(r.N, n) })
			if found {
				i++
			}
			// records are only appended, so this part does not change
			news, changed, ended := l.records[i:], l.changed, l.ended
			l.mu.Unlock()
			for _, r := range news {
				if ctx.Err() != nil {
					return
				}
				select {
				case out <- r:
					from = r.N
				case <-ctx.Done():
					return
				}
			}
			switch {
			case len(news) > 0: // there may be more by now
			case ended:
				return
			default:
				select {
				case <-changed:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out
}
