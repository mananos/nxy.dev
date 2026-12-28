package shell

import (
	"context"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/input"
)

// leaveWithin is how long a first Ctrl+C counts.
const leaveWithin = 3 * time.Second

// takers are who takes a key, in the order they are asked: one that reports
// true keeps it from those below. A part that takes keys adds its row.
func (s *shell) takers() []func(input.Key) bool {
	return []func(input.Key) bool{
		s.clip.waits, // a read of the clipboard holds what comes after it
		s.gather,     // the letters that come at once, which may be a dragged file
		s.pasteKey,
		s.mouseKey,
		s.memoryKey,
		s.settingsKey,
		s.scrollKey,
		s.fitKey,
		s.searchKey,
		s.leaveKey, // Ctrl+C
		s.stayKey,
		s.escKey,
		s.answerKey, // a question takes every key: the box is not seen, and keeps its draft
		s.menuKey,
		s.paneKey,
		s.openKey, // Ctrl+G
		s.listKey,
		s.homeKey,
		s.retryKey,
		s.dropKey, // a paste that is only paths of images
		s.editKey, // ↑ on an empty box, before what was sent
		s.boxKey,  // takes what is left
	}
}

// press applies keys and reports whether the person leaves.
func (s *shell) press(keys []input.Key) bool {
	defer s.completeArguments()
	takers := s.takers()
	for _, k := range keys {
		if s.fatal != nil {
			return true
		}
		for _, take := range takers {
			if take(k) {
				break
			}
		}
		if s.quitting {
			return true
		}
	}
	return false
}

// fitKey takes no key: from here on the boxes are read, which have to fit.
func (s *shell) fitKey(input.Key) bool {
	s.fit()
	return false
}

// searchKey gives a key to the search of the conversation.
func (s *shell) searchKey(k input.Key) bool {
	if !s.findKey(k) {
		return false
	}
	callOff(&s.leaving)
	return true
}

// leaveKey takes Ctrl+C: it erases what is written, and twice it leaves.
func (s *shell) leaveKey(k input.Key) bool {
	if k.Kind != input.CtrlC {
		return false
	}
	switch {
	case s.erase():
		callOff(&s.leaving)
	case s.leaving != nil:
		s.quitting = true
	default:
		s.leaving = s.after(leaveWithin, drawn(func(s *shell) { s.leaving = nil }))
	}
	return true
}

// stayKey takes no key: any other one than Ctrl+C gives up leaving.
func (s *shell) stayKey(input.Key) bool {
	callOff(&s.leaving)
	return false
}

// escKey closes what is open, and without it stops what runs.
func (s *shell) escKey(k input.Key) bool {
	if k.Kind != input.Esc {
		return false
	}
	switch {
	case s.menuView() != nil && s.menu.unask(): // nothing is deleted
	case s.menuView() != nil:
		s.closeMenu()
	case len(s.offering()) > 0:
		s.list.on = false // nor does closing this one stop the turn
	case s.paneView() != nil:
		s.pane = nil // back to the conversation, which goes on
	case s.dontChange(): // nor does this one stop the turn
	default:
		s.stop()
		s.nextQuestion() // the stop cancels them: none takes keys now
	}
	return true
}

// closeMenu closes the list, which does not stop the turn.
func (s *shell) closeMenu() {
	closed := s.menu.close()
	if s.signing.noProvider {
		s.say(s.Words.Say("shell.login.offer_closed"))
	}
	if closed != nil {
		closed(s)
	}
}

// retryKey tries the failed turn again, with no list over the box.
func (s *shell) retryKey(k input.Key) bool {
	if k.Kind != input.CtrlR {
		return false
	}
	if s.menuView() == nil {
		s.retry()
	}
	return true
}

// boxKey writes in the box, and submits what Enter ends.
func (s *shell) boxKey(k input.Key) bool {
	// Ctrl+Q is Enter for a message that waits; not with a list over the box
	later := k.Kind == input.CtrlQ && s.menuView() == nil
	if later {
		k = input.Key{Kind: input.Enter}
	}
	if s.unseen(k) {
		return true
	}
	before := s.box.Text()
	draft, ok := s.box.Handle(k)
	s.wrote(k, before)
	if ok {
		s.submit(draft, later)
	}
	return true
}

// erase empties what is being written, if it is seen and holds anything.
func (s *shell) erase() bool {
	if a := s.asks.current; a != nil { // the box of messages is not seen then
		return a.takesText() && a.box.Clear()
	}
	if s.menuView() != nil { // a list covers the box
		return false
	}
	return s.box.Clear()
}

// drafts are messages of only text, as the box takes them back.
func drafts(texts []string) (out []input.Draft) {
	for _, text := range texts {
		out = append(out, input.Draft{Text: text})
	}
	return out
}

// fit tells the boxes how wide they are seen and what is seen of a big paste or
// of an image.
func (s *shell) fit() {
	boxes := []*input.Box{&s.box}
	if a := s.asks.current; a != nil {
		boxes = append(boxes, &a.box)
	}
	for _, b := range boxes {
		b.Width, b.Label, b.ImageTag = s.painter.BoxWidth(s.cols), s.pasted, s.imageTag
	}
}

// pasted is what is seen of a big paste.
func (s *shell) pasted(lines, letters int) string {
	if lines > 10 {
		return s.Words.Say("shell.box.pasted_lines", "n", lines)
	}
	return s.Words.Say("shell.box.pasted_letters", "n", letters)
}

// imageTag is the tag of the nth image of a message.
func (s *shell) imageTag(n int) string { return s.Words.Say("shell.box.image", "n", n) }

// stop asks the engine to stop, apart: it may take long.
func (s *shell) stop() {
	if !s.msgs.stop() {
		return
	}
	s.unhint()
	s.summing.stop()
	engine := s.Chat
	s.aside(func(_ context.Context, back comeBack) {
		queued := engine.Stop()
		back(drawn(func(s *shell) { s.msgs.stoppedWith(queued) }))
	})
}

// settle puts back in the box what was queued, once the engine stopped and the
// message on its way, if any, has its answer.
func (s *shell) settle() {
	if back, ok := s.msgs.settle(); ok {
		s.box.Restore(back)
	}
}
