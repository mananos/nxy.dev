package terminal

// conhostClass is the class of the window that the console of Windows draws.
// With ConPTY the terminal is another program's, and the window of the console
// says nothing of it.
const conhostClass = "ConsoleWindowClass"

// consoleWindow is what is known of the window of a console, in pixels: the area
// inside it, the width of a scroll bar and the size of a letter.
type consoleWindow struct {
	class                     string
	width, height             int
	bar                       int
	letterWidth, letterHeight int
}

// windowCells are the columns and rows a screen has when the console informs
// cols by rows in the window w: more than those if the console was left smaller
// than its window. The room of a scroll bar, which may be inside the area, is not
// taken for columns that are missing.
func windowCells(cols, rows int, w consoleWindow) (int, int) {
	if w.class != conhostClass || w.letterWidth <= 0 || w.letterHeight <= 0 {
		return cols, rows
	}
	if (w.width-w.bar)/w.letterWidth > cols {
		cols = w.width / w.letterWidth
	}
	return cols, max(rows, w.height/w.letterHeight)
}

// mend takes the full screen again when the window of conhost is clearly bigger
// than the cols by rows the console informs, and reports whether it did. Made
// smaller and then as big as it was, conhost leaves the other screen small, and
// only entering it anew gives it the size of the window. What was drawn is gone
// with it. It is not done twice for a window of one size that it did not help.
func (t *Terminal) mend(cols, rows int) bool {
	if t.look == nil {
		return false
	}
	w := t.look()
	t.mu.Lock()
	defer t.mu.Unlock()
	if c, r := windowCells(cols, rows, w); c == cols && r == rows {
		t.tried = [2]int{}
		return false
	}
	at := [2]int{w.width, w.height}
	if t.lease == nil || !t.shown || at == t.tried {
		return false
	}
	t.tried = at
	t.writing.Lock() // not in the middle of a frame
	defer t.writing.Unlock()
	// every mode goes with it: some are of the screen that is left
	_, err := t.control.WriteString(fullOff + fullOn + pasteOn)
	return err == nil
}
