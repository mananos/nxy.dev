package shell

import (
	"cmp"
	"context"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/picture"
	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// mostImages is how many bytes the images of one message add up to at most.
const mostImages = 6 << 20

// pictures is the part that adds images to the box. An image is read apart, as
// shrinking it takes long, and the keys wait for it as they do for a paste.
type pictures struct {
	most int      // the bytes the images of one message add up to at most
	drag dragging // what came as keys at once, which may be a dragged file
}

// over reports whether images add up to more than one message takes.
func (p *pictures) over(images []input.Placed, more ...chat.Image) bool {
	total := 0
	for _, i := range images {
		total += len(i.Data)
	}
	for _, i := range more {
		total += len(i.Data)
	}
	return total > p.most
}

// attach puts an image at the cursor, or in place of the mention, if the message
// takes it; if not, it says so.
func (s *shell) attach(image chat.Image, overMention bool) bool {
	images, _ := s.box.Images()
	if s.pics.over(images, image) {
		s.warn(s.Words.Say("shell.image.too_much", "max", s.pics.most>>20))
		return false
	}
	s.box.Attach(image, overMention)
	if s.blind() {
		s.unhint() // so that it is told at once
	}
	return true
}

// model is the one in use: the one just chosen, or else that of the conversation.
func (s *shell) model() string { return cmp.Or(s.names.chosen, s.chat.Model) }

// blind reports whether the model in use is known not to see images.
func (s *shell) blind() bool { return s.names.blind[s.model()] }

// unseen takes an Enter that would send images to a model that does not see
// them: it opens the list of models, and the box stays as it is.
func (s *shell) unseen(k input.Key) bool {
	if k.Kind != input.Enter || !s.blind() || s.changing > 0 || s.feed.switching || s.menuView() != nil {
		return false
	}
	if images, _ := s.box.Images(); len(images) == 0 {
		return false
	}
	text, at := s.box.Text(), s.box.Cursor()
	// a backslash at the end of a line asks for a new one
	if strings.HasSuffix(text[:at], `\`) && (at == len(text) || text[at] == '\n') {
		return false
	}
	// a command of the shell says that it takes none
	if name, _, ok := command(text); ok && own[name].run != nil && !strings.Contains(text, "\n") {
		return false
	}
	s.unhint()
	s.models("")
	return true
}

// opened is the index of the image Ctrl+G opens, of the images of the box: the
// one the cursor touches, or else the last one.
func opened(images []input.Placed, touched int) int {
	if touched < 0 {
		return len(images) - 1
	}
	return touched
}

// openKey takes Ctrl+G: it opens apart the image opened says.
func (s *shell) openKey(k input.Key) bool {
	if k.Kind != input.CtrlG {
		return false
	}
	viewer, can := s.Files.(Viewer)
	images, at := s.box.Images()
	if len(images) == 0 || !can {
		return true
	}
	image := images[opened(images, at)].Image
	s.aside(func(_ context.Context, back comeBack) {
		err := viewer.OpenImage(image)
		back(drawn(func(s *shell) {
			if err != nil {
				s.warn(s.Words.Error(err))
			}
		}))
	})
	return true
}

// boxSeen reports whether what is added goes to the box of messages: a question
// and a list, or a view over the box, take none.
func (s *shell) boxSeen() bool {
	return s.asks.current == nil && s.menuView() == nil && s.paneView() == nil && !s.recalling() && !s.find.on()
}

// attachFile reads apart the file of the project chosen with @, and puts it in
// place of the mention. One that cannot be added leaves its path written.
func (s *shell) attachFile(name, written string) {
	of, files := s.clip.begin(s.asks.id()), s.Files
	s.aside(func(_ context.Context, back comeBack) {
		var image chat.Image
		data, err := files.Read(name)
		if err == nil {
			image, err = picture.Fit(data)
		}
		image.Name = name
		back(func(s *shell) outcome {
			held, ok := s.clip.done(of, s.asks.id())
			if !ok {
				return redraw
			}
			if err != nil {
				s.warn(s.Words.Error(err))
			}
			if err != nil || !s.attach(image, true) {
				s.box.Name(written)
				held = unsent(held)
			}
			if s.press(held) {
				return goAway
			}
			return drawAtOnce
		})
	})
}

// pastedImage adds the image read from the clipboard, or says why not, and then
// takes the keys that waited. It reports whether the person leaves.
func (s *shell) pastedImage(of *pasting, image chat.Image, err error) bool {
	held, ok := s.clip.done(of, s.asks.id())
	if !ok {
		return false
	}
	added := false
	switch {
	case !s.boxSeen():
		s.say(s.Words.Say("shell.image.no_place"))
	case err != nil:
		s.warn(s.Words.Error(err))
	default:
		added = s.attach(image, false)
	}
	if !added {
		held = unsent(held)
	}
	return s.press(held)
}

// drafted are the images of a message, in the order of their tags.
func drafted(d input.Draft) (images []chat.Image) {
	for _, p := range d.Images {
		images = append(images, p.Image)
	}
	return images
}

// shownImages are what is seen of the images of a message.
func shownImages(d input.Draft) (out []chat.Picture) {
	for _, p := range d.Images {
		out = append(out, p.Picture)
	}
	return out
}
