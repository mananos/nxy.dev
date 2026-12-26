package terminal

import (
	"strings"
	"testing"
)

func TestWindowCells(t *testing.T) {
	// a window of conhost with letters of 8 by 16 and a scroll bar of 17
	window := func(width, height int) consoleWindow {
		return consoleWindow{class: "ConsoleWindowClass", width: width, height: height, bar: 17, letterWidth: 8, letterHeight: 16}
	}
	pseudo := window(1184, 761)
	pseudo.class = "PseudoConsoleWindow"
	noLetter := window(1184, 761)
	noLetter.letterWidth, noLetter.letterHeight = 0, 0
	for _, c := range []struct {
		name               string
		cols, rows         int
		window             consoleWindow
		wantCols, wantRows int
	}{
		{"the window is bigger than the console", 58, 16, window(1184, 761), 148, 47},
		{"only taller", 148, 16, window(1184, 761), 148, 47},
		{"only wider", 58, 47, window(1184, 761), 148, 47},
		{"the same", 120, 30, window(960, 480), 120, 30},
		{"the room of the scroll bar is not of the text", 145, 47, window(1184, 761), 145, 47},
		{"the window is smaller", 120, 30, window(484, 261), 120, 30},
		{"minimized", 120, 30, window(0, 0), 120, 30},
		{"unknown letter", 58, 16, noLetter, 58, 16},
		{"a window of ConPTY", 58, 16, pseudo, 58, 16},
	} {
		if cols, rows := windowCells(c.cols, c.rows, c.window); cols != c.wantCols || rows != c.wantRows {
			t.Errorf("%s: %dx%d, want %dx%d", c.name, cols, rows, c.wantCols, c.wantRows)
		}
	}
}

// TestTerminalSize: a terminal is made with what reads the window of its
// console, and its size takes the screen again with it.
func TestTerminalSize(t *testing.T) {
	term := newTerminal(nil, nil, state{})
	if term.look == nil || term.measure == nil {
		t.Fatal("made without what reads its size")
	}
	var written strings.Builder
	term.control, term.lease, term.shown = &written, &reading{}, true
	term.look = func() consoleWindow {
		return consoleWindow{class: conhostClass, width: 1200, height: 704, bar: 17, letterWidth: 8, letterHeight: 16}
	}
	term.measure = func() (int, int, error) {
		if written.Len() == 0 {
			return 87, 18, nil // left small by conhost
		}
		return 150, 44, nil
	}
	for i, want := range [][2]int{{150, 43}, {150, 44}} {
		cols, rows, err := term.Size()
		if err != nil || cols != want[0] || rows != want[1] {
			t.Fatalf("look %d: %dx%d, %v; want %dx%d", i+1, cols, rows, err, want[0], want[1])
		}
	}
	if written.String() != fullOff+fullOn+pasteOn {
		t.Errorf("wrote %q", written.String())
	}
}

func TestTerminalTakesTheScreenAgain(t *testing.T) {
	var written strings.Builder
	now := consoleWindow{class: conhostClass, width: 1200, height: 704, bar: 17, letterWidth: 8, letterHeight: 16}
	term := &Terminal{control: &written, lease: &reading{}, shown: true, look: func() consoleWindow { return now }}
	asks := func(name string, cols, rows int, want bool) {
		t.Helper()
		written.Reset()
		sequences := ""
		if want {
			sequences = fullOff + fullOn + pasteOn
		}
		if got := term.mend(cols, rows); got != want || written.String() != sequences {
			t.Fatalf("%s: %v, wrote %q", name, got, written.String())
		}
	}
	asks("as big as its window", 150, 44, false)
	asks("left small", 87, 18, true)
	asks("it did not help", 87, 18, false)
	now.width = 1000
	asks("another size of window", 87, 18, true)
	asks("helped", 125, 44, false)
	asks("left small again, at the same size", 87, 18, true)

	term.tried = [2]int{}
	term.shown = false
	asks("without the full screen", 87, 18, false)
	term.shown, term.lease = true, nil
	asks("lent", 87, 18, false)

	// what is asked leaves every mode of the full screen on
	sequences := fullOff + fullOn + pasteOn
	for _, mode := range []string{"?1049", "?1002", "?1006", "?2004"} {
		if strings.LastIndex(sequences, mode+"h") <= strings.LastIndex(sequences, mode+"l") {
			t.Errorf("%s is left off", mode)
		}
	}
	if strings.LastIndex(sequences, "?25l") <= strings.LastIndex(sequences, "?25h") ||
		strings.LastIndex(sequences, keysOn) <= strings.LastIndex(sequences, keysOff) {
		t.Errorf("the cursor or the keys are not as in the full screen: %q", sequences)
	}
}
