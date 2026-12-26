package canvas

import (
	"strconv"
	"strings"
)

// Color is one of the terminal, one of its numbered colors or one of 24 bits.
// The zero Color is that of the terminal.
type Color uint32

const (
	kindIndex Color = 1 << 24
	kindRGB   Color = 2 << 24
	value     Color = 1<<24 - 1
)

// RGB is a color of 24 bits, as 0xRRGGBB.
func RGB(v uint32) Color { return kindRGB | Color(v)&value }

// Index is a numbered color of the terminal: the first 16 are those of its
// theme, the rest those of the table of 256.
func Index(n int) Color { return kindIndex | Color(n&0xff) }

// The palette of the design.
var (
	Background = RGB(0x0a0a0b)
	Me         = RGB(0x161513) // behind what the person said
	Card       = RGB(0x141414)
	Border     = RGB(0x3a3833)
	Text       = RGB(0xdad8d2)
	Secondary  = RGB(0x97948c)
	Faint      = RGB(0x6e6a62)
	Yellow     = RGB(0xfdbf01)
	Gold       = RGB(0xd9b45c)
	Good       = RGB(0x86c795)
	Bad        = RGB(0xe07a7a)
	Warning    = RGB(0xff9f43)
	Keyword    = RGB(0xc39bd6)
	Name       = RGB(0x8ab4dc)
	CodeBg     = RGB(0x111112) // behind a block of code
	Number     = Warning       // of code
	Literal    = Good          // a text of code
)

// Mix is the color at num of den of the way from a to b, both of 24 bits.
func Mix(a, b Color, num, den int) Color {
	den = max(den, 1)
	num = min(max(num, 0), den)
	channel := func(shift int) uint32 {
		from, to := int(a&value)>>shift&0xff, int(b&value)>>shift&0xff
		return uint32(from+(to-from)*num/den) << shift
	}
	return RGB(channel(16) | channel(8) | channel(0))
}

// Faded is s as it is seen behind what is in front: its colors toward the
// ground, and without colors dim and not bold.
func (s Style) Faded(noColor bool) Style {
	s.Bold, s.Reverse = false, false
	if noColor {
		s.Dim = true
		return s
	}
	// what has no color of 24 bits is taken for text
	if s.Fg&^value != kindRGB {
		s.Fg = Text
	}
	s.Fg = Mix(s.Fg, Background, 3, 5)
	if s.Bg&^value == kindRGB {
		s.Bg = Mix(s.Bg, Background, 3, 5)
	}
	return s
}

// Level is how much color a terminal is given.
type Level int

const (
	TrueColor Level = iota // 24 bits
	Color256
	NoColor // bold, dim and italic stay
)

// codes are the parameters of the order that sets a style, "" for that of the
// terminal.
func (s Style) codes(level Level) string {
	var out []string
	if s.Bold {
		out = append(out, "1")
	}
	if s.Dim {
		out = append(out, "2")
	}
	if s.Italic {
		out = append(out, "3")
	}
	if s.Reverse {
		out = append(out, "7")
	}
	if level != NoColor {
		if c := s.Fg.codes(level, 30); c != "" {
			out = append(out, c)
		}
		if c := s.Bg.codes(level, 40); c != "" {
			out = append(out, c)
		}
	}
	return strings.Join(out, ";")
}

// codes are those of a color, base being 30 for the text and 40 for what is
// behind it.
func (c Color) codes(level Level, base int) string {
	v := int(c & value)
	switch c &^ value {
	case kindRGB:
		r, g, b := v>>16, v>>8&0xff, v&0xff
		if level == Color256 {
			return Index(nearest(r, g, b)).codes(level, base)
		}
		return strconv.Itoa(base+8) + ";2;" + strconv.Itoa(r) + ";" + strconv.Itoa(g) + ";" + strconv.Itoa(b)
	case kindIndex:
		switch {
		case v < 8:
			return strconv.Itoa(base + v)
		case v < 16:
			return strconv.Itoa(base + 60 + v - 8)
		}
		return strconv.Itoa(base+8) + ";5;" + strconv.Itoa(v)
	}
	return ""
}

// steps are the values of each channel in the cube of the table of 256.
var steps = [6]int{0, 95, 135, 175, 215, 255}

// nearest is the color of the table of 256 closest to one of 24 bits: of the
// cube or of the greys, as the first 16 change with the theme.
func nearest(r, g, b int) int {
	distance := func(x, y, z int) int { return (r-x)*(r-x) + (g-y)*(g-y) + (b-z)*(b-z) }
	step := func(v int) int {
		best := 0
		for i, s := range steps {
			if max(v-s, s-v) < max(v-steps[best], steps[best]-v) {
				best = i
			}
		}
		return best
	}
	cr, cg, cb := step(r), step(g), step(b)
	best, least := 16+36*cr+6*cg+cb, distance(steps[cr], steps[cg], steps[cb])
	for i := range 24 {
		grey := 8 + 10*i
		if d := distance(grey, grey, grey); d < least {
			best, least = 232+i, d
		}
	}
	return best
}
