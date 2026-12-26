package shell

import (
	"context"
	"errors"
	"path"
	"runtime"
	"strings"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/picture"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// A file dragged to the terminal comes as its path: pasted or, in cmd, as keys.

// burstWithin is the most there is between two reads of keys that came at once:
// nobody types that fast.
const burstWithin = 20 * time.Millisecond

// burstMost is the bytes of a burst from which on it is no dragged file: cmd
// gives a long text pasted as keys too.
const burstMost = 4096

// dragging is what came as keys at once.
type dragging struct {
	text string
	last time.Time // when the last read arrived
	off  context.CancelFunc
}

// read is told when something is read: what comes after a while is another burst.
func (d *dragging) read(at time.Time) {
	if at.Sub(d.last) >= burstWithin {
		d.text = ""
	}
	d.last = at
}

// gather keeps the letters that come at once, on Windows, where a dragged file
// may come as keys. A key that is no letter ends them, and waits if they are a
// path of an image, which is then read.
func (s *shell) gather(k input.Key) bool {
	if runtime.GOOS != "windows" || s.Files == nil {
		return false
	}
	if k.Kind == input.Rune && s.boxSeen() {
		if len(s.pics.drag.text) >= burstMost {
			callOff(&s.pics.drag.off)
			return false
		}
		s.pics.drag.text += k.Text
		callOff(&s.pics.drag.off)
		s.pics.drag.off = s.after(burstWithin, drawn(func(s *shell) { s.dragged() }))
		return false
	}
	s.dragged()
	s.pics.drag.text = ""
	return s.clip.waits(k)
}

// dragged reads the images of what came at once, if it is only their paths.
func (s *shell) dragged() {
	callOff(&s.pics.drag.off)
	if len(s.pics.drag.text) >= burstMost || s.clip.pending != nil || !s.boxSeen() {
		return
	}
	if paths := input.Paths(s.pics.drag.text, runtime.GOOS); paths != nil {
		s.drop(paths, s.pics.drag.text, nil)
		s.pics.drag.text = ""
	}
}

// dropKey takes a paste that is only paths of images, to add them.
func (s *shell) dropKey(k input.Key) bool {
	if k.Kind != input.Paste || s.Files == nil || !s.boxSeen() {
		return false
	}
	paths := input.Paths(k.Text, runtime.GOOS)
	if paths == nil {
		return false
	}
	s.drop(paths, "", &k)
	return true
}

// drop reads apart the images of paths, with the keys waiting, and adds them in
// place of written, or at the cursor. If one cannot be added, what was pasted, if
// it was, goes in as text, and why is told if it is too big or cannot be read.
func (s *shell) drop(paths []string, written string, pasted *input.Key) {
	of, files := s.clip.begin(s.asks.id()), s.Files
	s.aside(func(_ context.Context, back comeBack) {
		images, why := readImages(files, paths)
		back(func(s *shell) outcome {
			held, ok := s.clip.done(of, s.asks.id())
			if !ok {
				return redraw
			}
			added := false
			if images != nil && s.boxSeen() {
				placed, _ := s.box.Images()
				if s.pics.over(placed, images...) {
					why = words.NewFault("shell.image.too_much", "max", s.pics.most>>20)
				} else {
					if pasted != nil {
						s.box.Drop(pasted.Text, images)
						added = true
					} else {
						added = s.box.Swap(written, images)
					}
				}
			}
			if !added {
				if pasted != nil {
					s.boxKey(*pasted)
				}
				if why != nil {
					s.warn(s.Words.Say("shell.image.stayed", "why", s.Words.Error(why)))
					held = unsent(held)
				}
			}
			if s.press(held) {
				return goAway
			}
			return drawAtOnce
		})
	})
}

// tooHeavy is the fault of a file too big to be read: errors.Is tells it by its
// key, whatever its data.
var tooHeavy = words.NewFault("shell.image.too_heavy", "max", 0)

// readImages reads the images of paths, all or none. It gives why only for what
// is worth telling: one that is too big or cannot be read. The rest, as one that
// is not there or has keys, is only text.
func readImages(files Files, paths []string) (images []chat.Image, why error) {
	for _, p := range paths {
		data, err := files.ReadPath(p)
		if err != nil {
			if errors.Is(err, tooHeavy) {
				return nil, err
			}
			return nil, nil
		}
		image, err := picture.Fit(data)
		if err != nil {
			return nil, err
		}
		image.Name = path.Base(strings.ReplaceAll(p, `\`, "/"))
		images = append(images, image)
	}
	return images, nil
}
