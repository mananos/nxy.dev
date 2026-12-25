// Package screentest is a terminal that is not there, for tests: it keeps what
// would be seen, with its colors, and fails on the orders it does not know.
package screentest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Cell is what one cell of the terminal shows. The one a wide character covers
// has no Text.
type Cell struct {
	Text  string
	Style canvas.Style
}

// buffer is one of the two screens of a terminal.
type buffer struct {
	rows     [][]Cell
	row, col int // col is the width after the last cell of a row is written
	// the keys with a modifier asked for on this screen, in the two ways
	kitty     int  // how many times its protocol was pushed
	otherKeys bool // modifyOtherKeys of xterm
}

// Screen is a terminal with its main screen, which keeps what scrolls off, and
// the other one. It is not safe for concurrent use.
type Screen struct {
	// Console takes also what the console of Windows writes of its own when it
	// writes again what a program wrote, and what of it changes nothing seen is
	// left out instead of being an error.
	Console bool

	width, height int
	main, other   buffer
	alternate     bool
	history       []string
	style         canvas.Style
	modes         map[int]bool // the private ones, as ?25 or ?2026
	touched       map[int]bool
	pending       string // the start of an order cut in two writes
	err           error
}

// New is an empty terminal of width by height cells.
func New(width, height int) *Screen {
	s := &Screen{modes: map[int]bool{7: true, 25: true}, touched: map[int]bool{}}
	s.Resize(width, height)
	return s
}

// Size is the width and height of the terminal.
func (s *Screen) Size() (width, height int) { return s.width, s.height }

// Resize changes the size, cutting what no longer fits. Nothing is wrapped
// again.
func (s *Screen) Resize(width, height int) {
	s.width, s.height = max(width, 1), max(height, 1)
	for _, b := range []*buffer{&s.main, &s.other} {
		for len(b.rows) > s.height { // the rows above the cursor go first
			if b.row > 0 {
				if b == &s.main {
					s.history = append(s.history, plain(b.rows[0]))
				}
				b.rows = b.rows[1:]
				b.row--
			} else {
				b.rows = b.rows[:len(b.rows)-1]
			}
		}
		for len(b.rows) < s.height {
			b.rows = append(b.rows, s.blank(s.width, canvas.Style{}))
		}
		for i, r := range b.rows {
			if len(r) < s.width {
				r = append(r, s.blank(s.width-len(r), canvas.Style{})...)
			}
			b.rows[i] = r[:s.width]
		}
		b.row, b.col = min(b.row, s.height-1), min(b.col, s.width-1)
	}
}

func (s *Screen) active() *buffer {
	if s.alternate {
		return &s.other
	}
	return &s.main
}

// Err is the first thing written that a terminal of nxy is never to be sent.
func (s *Screen) Err() error { return s.err }

func (s *Screen) fail(format string, args ...any) {
	if s.err == nil {
		s.err = fmt.Errorf(format, args...)
	}
}

// Alternate reports whether the other screen is the one shown.
func (s *Screen) Alternate() bool { return s.alternate }

// Mode reports whether a private mode is set.
func (s *Screen) Mode(n int) bool { return s.modes[n] }

// CursorHidden reports whether the cursor is not shown.
func (s *Screen) CursorHidden() bool { return !s.modes[25] }

// KeysAsked reports whether the keys with a modifier are still asked for, on
// either screen.
func (s *Screen) KeysAsked() bool { return s.main.keys() || s.other.keys() }

func (b *buffer) keys() bool { return b.kitty > 0 || b.otherKeys }

// Cursor is where the cursor is.
func (s *Screen) Cursor() (row, col int) {
	b := s.active()
	return b.row, min(b.col, s.width-1)
}

// Cell is what is at a place of the screen shown.
func (s *Screen) Cell(row, col int) Cell { return s.active().rows[row][col] }

// Row is the text of a row of the screen shown, without trailing spaces.
func (s *Screen) Row(row int) string { return plain(s.active().rows[row]) }

// Text is the screen shown, without trailing spaces and empty rows.
func (s *Screen) Text() string {
	var out []string
	for _, r := range s.active().rows {
		out = append(out, plain(r))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// History is what scrolled off the main screen.
func (s *Screen) History() string { return strings.Join(s.history, "\n") }

// Touched are the rows written or erased since the last call, in order.
func (s *Screen) Touched() []int {
	var out []int
	for y := range s.touched {
		out = append(out, y)
	}
	slices.Sort(out)
	clear(s.touched)
	return out
}

func plain(row []Cell) string {
	var out strings.Builder
	for _, c := range row {
		out.WriteString(c.Text)
	}
	return strings.TrimRight(out.String(), " ")
}

func (s *Screen) blank(n int, st canvas.Style) []Cell {
	out := make([]Cell, n)
	for i := range out {
		out[i] = Cell{" ", canvas.Style{Bg: st.Bg}}
	}
	return out
}

// Write takes what would be sent to a terminal. It never fails: see Err.
func (s *Screen) Write(p []byte) (int, error) {
	s.WriteString(string(p))
	return len(p), nil
}

// WriteString is Write of a string.
func (s *Screen) WriteString(out string) (int, error) {
	n := len(out)
	out, s.pending = s.pending+out, ""
	for out != "" {
		size := 1
		switch c := out[0]; {
		case c == '\r':
			s.active().col = 0
		case c == '\n':
			s.newline()
		case c == '\b' && s.Console:
			s.active().col = max(min(s.active().col, s.width-1)-1, 0)
		case c == 0x1b:
			size = s.escape(out)
			if size == 0 {
				s.pending = out
				return n, nil
			}
		case c < 0x20 || c == 0x7f:
			if s.Console { // a bell or a tab moves nothing nxy draws
				break
			}
			s.fail("control %U reaches the terminal", c)
		default:
			size = strings.IndexFunc(out, func(r rune) bool { return r < 0x20 || r >= 0x7f && r < 0xa0 })
			if size < 0 {
				size = len(out)
			}
			if size == 0 { // a control of the second range
				r, w := utf8.DecodeRuneInString(out)
				s.fail("control %U reaches the terminal", r)
				size = w
				break
			}
			for text := out[:size]; text != ""; {
				g, w := canvas.Cluster(text)
				s.put(g, w)
				text = text[len(g):]
			}
		}
		out = out[size:]
	}
	return n, nil
}

func (s *Screen) newline() {
	b := s.active()
	if b.row < s.height-1 {
		b.row++
		return
	}
	if !s.alternate {
		s.history = append(s.history, plain(b.rows[0]))
	}
	b.rows = append(b.rows[1:], s.blank(s.width, s.style))
	for y := range s.height {
		s.touched[y] = true
	}
}

func (s *Screen) put(g string, w int) {
	b := s.active()
	if w == 0 {
		if x := min(b.col, s.width) - 1; x >= 0 {
			b.rows[b.row][x].Text += g
			s.touched[b.row] = true
		}
		return
	}
	if b.col+w > s.width {
		if s.modes[7] {
			b.col = 0
			s.newline()
		} else {
			b.col = max(s.width-w, 0)
		}
	}
	if w > s.width {
		return
	}
	row := b.rows[b.row]
	// half of a wide character does not stay
	if b.col > 0 && row[b.col].Text == "" {
		row[b.col-1].Text = " "
	}
	for x := b.col + w; x < s.width && row[x].Text == ""; x++ {
		row[x].Text = " "
	}
	row[b.col] = Cell{g, s.style}
	for k := 1; k < w; k++ {
		row[b.col+k] = Cell{"", s.style}
	}
	b.col += w
	s.touched[b.row] = true
}

// escape obeys the order out starts with and returns its length, 0 if it is not
// whole yet.
func (s *Screen) escape(out string) int {
	if len(out) < 2 {
		return 0
	}
	if out[1] == ']' { // title, clipboard: nothing of it is seen
		for i := 2; i < len(out); i++ {
			if out[i] == 0x07 {
				return i + 1
			}
			if out[i] == '\\' && out[i-1] == 0x1b {
				return i + 1
			}
		}
		return 0
	}
	if out[1] != '[' {
		if s.Console {
			if out[1] == '(' || out[1] == ')' { // the set of characters
				if len(out) < 3 {
					return 0
				}
				return 3
			}
			return 2
		}
		s.fail("unknown escape %q", out[:2])
		return 2
	}
	j := 2
	for j < len(out) && (out[j] < 0x40 || out[j] > 0x7e) {
		j++
	}
	if j == len(out) {
		return 0
	}
	arg, final := out[2:j], out[j]
	if s.keyboard(arg, final) {
		return j + 1
	}
	private := strings.HasPrefix(arg, "?")
	var args []int
	for _, a := range strings.Split(strings.TrimPrefix(arg, "?"), ";") {
		n, err := strconv.Atoi(a)
		if err != nil && a != "" {
			s.fail("unknown sequence %q", out[:j+1])
			return j + 1
		}
		args = append(args, n)
	}
	switch {
	case private && (final == 'h' || final == 'l'):
		for _, n := range args {
			s.setMode(n, final == 'h')
		}
	case private:
		s.fail("unknown sequence %q", out[:j+1])
	case final == 'm':
		s.sgr(args)
	default:
		if !s.move(args, final) {
			s.fail("unknown sequence %q", out[:j+1])
		}
	}
	return j + 1
}

// keyboard obeys the orders that ask for the keys with a modifier and give them
// back.
func (s *Screen) keyboard(arg string, final byte) bool {
	b := s.active()
	switch arg + string(final) {
	case ">4;2m":
		b.otherKeys = true
	case ">4m":
		b.otherKeys = false
	case ">1u":
		b.kitty++
	case "<u":
		if b.kitty == 0 && !s.Console {
			s.fail("keys given back that were not asked for")
		}
		b.kitty = max(b.kitty-1, 0)
	default:
		return false
	}
	return true
}

func (s *Screen) setMode(n int, on bool) {
	switch n {
	case 7, 25, 1000, 1002, 1003, 1004, 1006, 2004, 2026:
	case 47, 1047, 1049:
		if on && !s.alternate {
			s.other = buffer{row: s.main.row, col: s.main.col}
			for range s.height {
				s.other.rows = append(s.other.rows, s.blank(s.width, canvas.Style{}))
			}
		}
		if !on && s.alternate && s.other.keys() && !s.Console {
			s.fail("the other screen is left with its keys asked for")
		}
		s.alternate = on
	default:
		s.fail("unknown mode %d", n)
	}
	s.modes[n] = on
}

// move obeys the orders that move the cursor or erase.
func (s *Screen) move(args []int, final byte) bool {
	b := s.active()
	n := max(args[0], 1)
	col := min(b.col, s.width-1)
	switch final {
	case 'A':
		b.row, b.col = max(b.row-n, 0), col
	case 'B':
		b.row, b.col = min(b.row+n, s.height-1), col
	case 'C':
		b.col = min(col+n, s.width-1)
	case 'D':
		b.col = max(col-n, 0)
	case 'G':
		b.col = min(n, s.width) - 1
	case 'H', 'f':
		x := 1
		if len(args) > 1 {
			x = max(args[1], 1)
		}
		b.row, b.col = min(n, s.height)-1, min(x, s.width)-1
	case 'J':
		switch args[0] {
		case 0:
			s.erase(b.row, col, s.width)
			for y := b.row + 1; y < s.height; y++ {
				s.erase(y, 0, s.width)
			}
		case 1:
			for y := range b.row {
				s.erase(y, 0, s.width)
			}
			s.erase(b.row, 0, col+1)
		case 2:
			for y := range s.height {
				s.erase(y, 0, s.width)
			}
		case 3:
			s.history = nil
		default:
			return false
		}
	case 'K':
		switch args[0] {
		case 0:
			s.erase(b.row, col, s.width)
		case 1:
			s.erase(b.row, 0, col+1)
		case 2:
			s.erase(b.row, 0, s.width)
		default:
			return false
		}
	case 'X', 'd':
		if !s.Console {
			return false
		}
		if final == 'd' {
			b.row, b.col = min(n, s.height)-1, col
		} else {
			s.erase(b.row, col, min(col+n, s.width))
		}
	default:
		return false
	}
	return true
}

// erase blanks the cells of a row from one column to another, with the
// background of the moment.
func (s *Screen) erase(y, from, to int) {
	copy(s.active().rows[y][from:to], s.blank(to-from, s.style))
	s.touched[y] = true
}

// sgr obeys the order that sets the style.
func (s *Screen) sgr(args []int) {
	for i := 0; i < len(args); i++ {
		switch n := args[i]; {
		case n == 0:
			s.style = canvas.Style{}
		case n == 1:
			s.style.Bold = true
		case n == 2:
			s.style.Dim = true
		case n == 3:
			s.style.Italic = true
		case n == 7:
			s.style.Reverse = true
		case n == 27:
			s.style.Reverse = false
		case n == 22:
			s.style.Bold, s.style.Dim = false, false
		case n == 23:
			s.style.Italic = false
		case n >= 30 && n <= 37:
			s.style.Fg = canvas.Index(n - 30)
		case n >= 90 && n <= 97:
			s.style.Fg = canvas.Index(n - 90 + 8)
		case n >= 40 && n <= 47:
			s.style.Bg = canvas.Index(n - 40)
		case n >= 100 && n <= 107:
			s.style.Bg = canvas.Index(n - 100 + 8)
		case n == 39:
			s.style.Fg = 0
		case n == 49:
			s.style.Bg = 0
		case n == 38 || n == 48:
			var c canvas.Color
			switch {
			case i+2 < len(args) && args[i+1] == 5:
				c, i = canvas.Index(args[i+2]), i+2
			case i+4 < len(args) && args[i+1] == 2:
				c, i = canvas.RGB(uint32(args[i+2]<<16|args[i+3]<<8|args[i+4])), i+4
			default:
				s.fail("unknown color %v", args)
				return
			}
			if n == 38 {
				s.style.Fg = c
			} else {
				s.style.Bg = c
			}
		default:
			s.fail("unknown style %d", n)
		}
	}
}
