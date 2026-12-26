package input

import (
	"bytes"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Kind is what a key does.
type Kind int

// The keys. Rune and Paste carry their text.
const (
	Rune Kind = iota
	Paste
	Enter
	NewLine // Ctrl+J, or Enter with a modifier
	Esc
	Tab
	Backspace
	Delete
	WordBackspace
	WordDelete
	Left
	Right
	Up
	Down
	WordLeft
	WordRight
	Home
	End
	KillToStart
	KillToEnd
	CtrlC
	CtrlD
	CtrlS
	CtrlO
	CtrlT
	CtrlQ
	CtrlR
	CtrlG
	PageUp
	PageDown
	Undo        // Ctrl+Z or Ctrl+_
	Find        // Ctrl+F
	PrevMessage // Ctrl or Alt with Up
	NextMessage // Ctrl or Alt with Down
	// The mouse. These carry where it happened.
	WheelUp
	WheelDown
	MousePress // of the left button, as the two that follow
	MouseDrag
	MouseRelease
	// What asks for the clipboard: Ctrl+V or Alt+V, and a press of the other two
	// buttons, which carry where it happened too.
	PasteKey
	RightPress
	MiddlePress
)

// Key is one key press, one whole paste or one thing the mouse did.
type Key struct {
	Kind     Kind
	Text     string
	Col, Row int // of the mouse, from 0 at the top left
}

// EscWait is how long a Pending decoder waits for the rest of a sequence before
// Flush: an Esc alone and the start of an arrow are the same byte.
const EscWait = 50 * time.Millisecond

const esc = 0x1b

var (
	pasteEnd = []byte("\x1b[201~")
	sgrMouse = []byte("\x1b[<")
	oldMouse = []byte("\x1b[M")
)

var controls = map[byte]Kind{
	'\r': Enter, '\n': NewLine, '\t': Tab,
	0x7f: Backspace,
	// Windows Terminal and most Linux terminals send 0x08 for Ctrl+Backspace.
	0x08: WordBackspace,
	0x17: WordBackspace,   // Ctrl+W
	0x01: Home, 0x05: End, // Ctrl+A, Ctrl+E
	0x02: Left, 0x06: Find, // Ctrl+B, Ctrl+F
	0x10: Up, 0x0e: Down, // Ctrl+P, Ctrl+N
	0x15: KillToStart, 0x0b: KillToEnd, // Ctrl+U, Ctrl+K
	0x03: CtrlC, 0x04: CtrlD,
	0x11: CtrlQ, 0x12: CtrlR, 0x13: CtrlS,
	0x0f: CtrlO, 0x14: CtrlT,
	0x07: CtrlG,
	0x16: PasteKey,         // Ctrl+V
	0x1a: Undo, 0x1f: Undo, // Ctrl+Z, Ctrl+_
}

// Decoder reads keys from a byte stream that may be cut anywhere. The zero value
// is ready to use.
type Decoder struct {
	buf     []byte // the start of a key not complete yet
	paste   []byte
	pasting bool
}

// Feed adds what was read and returns the keys completed by it.
func (d *Decoder) Feed(b []byte) []Key {
	d.buf = append(d.buf, b...)
	var out []Key
	for len(d.buf) > 0 {
		if d.pasting {
			if !d.readPaste(&out) {
				break
			}
			continue
		}
		n := d.next(&out)
		if n == 0 {
			break
		}
		d.buf = d.buf[n:]
	}
	return out
}

// Pending reports that an escape is waiting for what follows it. The start of a
// mouse sequence is not one: nobody types it, and dropping it would leave the
// rest to be read as text.
func (d *Decoder) Pending() bool {
	return !d.pasting && len(d.buf) > 0 && d.buf[0] == esc &&
		!bytes.HasPrefix(d.buf, sgrMouse) && !bytes.HasPrefix(d.buf, oldMouse)
}

// Flush ends the wait: an escape alone is the Esc key and an unfinished sequence
// is dropped. An open paste and half a letter are kept.
func (d *Decoder) Flush() []Key {
	if !d.Pending() {
		return nil
	}
	alone := len(d.buf) == 1
	d.buf = d.buf[:0]
	if alone {
		return []Key{{Kind: Esc}}
	}
	return nil
}

// readPaste moves the buffer into the paste and, at the end mark, emits it.
func (d *Decoder) readPaste(out *[]Key) bool {
	from := max(0, len(d.paste)-len(pasteEnd)+1)
	d.paste = append(d.paste, d.buf...)
	d.buf = d.buf[:0]
	i := bytes.Index(d.paste[from:], pasteEnd)
	if i < 0 {
		return false
	}
	i += from
	d.buf = append(d.buf, d.paste[i+len(pasteEnd):]...)
	if k, ok := Pasted(string(d.paste[:i])); ok {
		*out = append(*out, k)
	}
	d.paste, d.pasting = nil, false
	return true
}

// Pasted is the key of a pasted text, from the terminal or from the clipboard.
// Only text, new lines and tabs are left in it: a paste must not be able to drive
// the terminal when it is drawn. It reports false if nothing is left.
func Pasted(text string) (Key, bool) {
	text = canvas.Clean(strings.ToValidUTF8(text, ""), "\t")
	return Key{Kind: Paste, Text: text}, text != ""
}

// next decodes the key at the start of the buffer and returns how many bytes it
// took, 0 when more are needed.
func (d *Decoder) next(out *[]Key) int {
	c := d.buf[0]
	switch {
	case c == esc:
		return d.escape(out)
	case c < 0x20 || c == 0x7f:
		if kind, ok := controls[c]; ok {
			*out = append(*out, Key{Kind: kind})
		}
		return 1
	}
	if !utf8.FullRune(d.buf) {
		return 0
	}
	r, n := utf8.DecodeRune(d.buf)
	if !(r == utf8.RuneError && n == 1) && !unicode.IsControl(r) {
		*out = append(*out, Key{Kind: Rune, Text: string(r)})
	}
	return n
}

// escape decodes a buffer that starts with ESC.
func (d *Decoder) escape(out *[]Key) int {
	if len(d.buf) < 2 {
		return 0
	}
	emit := func(kind Kind) { *out = append(*out, Key{Kind: kind}) }
	switch c := d.buf[1]; c {
	case '[':
		return d.csi(out)
	case 'O':
		if len(d.buf) < 3 {
			return 0
		}
		if kind, ok := final(d.buf[2]); ok {
			emit(kind)
		}
		return 3
	case '\r', '\n':
		emit(NewLine)
	case 0x7f, 0x08:
		emit(WordBackspace)
	case 'b':
		emit(WordLeft)
	case 'f':
		emit(WordRight)
	case 'd':
		emit(WordDelete)
	case 'v':
		emit(PasteKey)
	default:
		if c < 0x20 { // another key right after Esc
			emit(Esc)
			return 1
		}
		// Alt with a letter does nothing
		if !utf8.FullRune(d.buf[1:]) {
			return 0
		}
		_, n := utf8.DecodeRune(d.buf[1:])
		return 1 + n
	}
	return 2
}

// csi decodes ESC [ parameters final.
func (d *Decoder) csi(out *[]Key) int {
	if bytes.HasPrefix(d.buf, oldMouse) {
		return d.skipOldMouse()
	}
	i := 2
	for i < len(d.buf) && d.buf[i] >= 0x20 && d.buf[i] <= 0x3f {
		i++
	}
	if i == len(d.buf) {
		return 0
	}
	last := d.buf[i]
	if last < 0x40 || last > 0x7e {
		return i // broken: what follows is read on its own
	}
	if bytes.HasPrefix(d.buf, sgrMouse) {
		if k, ok := mouse(string(d.buf[len(sgrMouse):i]), last); ok {
			*out = append(*out, k)
		}
		return i + 1
	}
	first, rest, _ := strings.Cut(string(d.buf[2:i]), ";")
	mod, third, _ := strings.Cut(rest, ";")
	number := param(first)
	// the modifier is 1 plus the bits of those held and of the locks on
	m := max(param(mod)-1, 0) &^ (capsLock | numLock)
	// a key with a modifier, as it comes once asked for: CSI code ; modifier u,
	// and CSI 27 ; modifier ; code ~ of xterm
	if last == 'u' || last == '~' && number == 27 {
		if last == '~' {
			number = param(third)
		}
		if k, ok := modified(number, m); ok {
			*out = append(*out, k)
		}
		return i + 1
	}
	word := m&(altKey|ctrlKey) != 0

	kind, ok := final(last)
	if last == '~' {
		switch number {
		case 1, 7:
			kind, ok = Home, true
		case 4, 8:
			kind, ok = End, true
		case 3:
			kind, ok = Delete, true
		case 5:
			kind, ok = PageUp, true
		case 6:
			kind, ok = PageDown, true
		case 200:
			d.pasting = true
		}
	}
	if !ok {
		return i + 1
	}
	if word {
		switch kind {
		case Left:
			kind = WordLeft
		case Right:
			kind = WordRight
		case Delete:
			kind = WordDelete
		case Up:
			kind = PrevMessage
		case Down:
			kind = NextMessage
		}
	}
	*out = append(*out, Key{Kind: kind})
	return i + 1
}

// The bits of the modifier of a key.
const (
	shiftKey = 1
	altKey   = 2
	ctrlKey  = 4
	capsLock = 64
	numLock  = 128
)

// The codes that are no letter, and those of the keys that have none, which are
// taken from the area of Unicode for private use.
const (
	codeBackspace = 8
	codeTab       = 9
	codeEnter     = 13
	codeEsc       = 27
	codeDelete    = 127
	firstPrivate  = 0xe000
	lastPrivate   = 0xf8ff
	codePadEnter  = 57414
)

// param is the number a parameter starts with, before its subparameters; 0 if
// it has none.
func param(s string) int {
	s, _, _ = strings.Cut(s, ":")
	n, _ := strconv.Atoi(s)
	return n
}

// modified is the key of a code, the character of the key, with its modifiers.
// It reports false for what nothing is done with.
func modified(code, m int) (Key, bool) {
	if m&^(shiftKey|altKey|ctrlKey) != 0 {
		return Key{}, false
	}
	is := func(kind Kind) (Key, bool) { return Key{Kind: kind}, true }
	switch code {
	case codeEnter, codePadEnter:
		if m == 0 {
			return is(Enter)
		}
		return is(NewLine)
	case codeEsc:
		return is(Esc)
	case codeTab:
		if m == 0 {
			return is(Tab)
		}
		return Key{}, false
	case codeBackspace, codeDelete:
		if m&(altKey|ctrlKey) != 0 {
			return is(WordBackspace)
		}
		return is(Backspace)
	}
	r := rune(code)
	switch m &^ shiftKey {
	case ctrlKey:
		// Ctrl+_ undoes, which some tell as the key of the hyphen with Shift
		if r == '_' || r == '/' || r == '-' && m&shiftKey != 0 {
			return is(Undo)
		}
		if r = unicode.ToLower(r); r >= 'a' && r <= 'z' {
			kind, ok := controls[byte(r-'a'+1)]
			return Key{Kind: kind}, ok
		}
	case altKey:
		switch unicode.ToLower(r) {
		case 'b':
			return is(WordLeft)
		case 'f':
			return is(WordRight)
		case 'd':
			return is(WordDelete)
		case 'v':
			return is(PasteKey)
		}
	case 0:
		if code > utf8.MaxRune || !unicode.IsPrint(r) || r >= firstPrivate && r <= lastPrivate {
			return Key{}, false
		}
		if m&shiftKey != 0 {
			r = unicode.ToUpper(r)
		}
		return Key{Kind: Rune, Text: string(r)}, true
	}
	return Key{}, false
}

// skipOldMouse takes ESC [ M and the three bytes that follow it, which a
// terminal without the SGR format sends. A control byte among them means it was
// cut short: that byte is read on its own.
func (d *Decoder) skipOldMouse() int {
	end := len(oldMouse) + 3
	for i := len(oldMouse); i < min(len(d.buf), end); i++ {
		if d.buf[i] < 0x20 {
			return i
		}
	}
	if len(d.buf) < end {
		return 0
	}
	return end
}

// mouse reads an SGR report, ESC [ < button ; column ; row and M, or m on
// letting go. It reports false for what nothing is done with.
func mouse(params string, last byte) (Key, bool) {
	fields := strings.Split(params, ";")
	if len(fields) != 3 || last != 'M' && last != 'm' {
		return Key{}, false
	}
	var n [3]int
	for i, f := range fields {
		v, err := strconv.Atoi(f)
		if err != nil || v < 0 {
			return Key{}, false
		}
		n[i] = v
	}
	if n[1] < 1 || n[2] < 1 {
		return Key{}, false
	}
	// shift 4, alt 8 and ctrl 16 change nothing
	var kind Kind
	switch button := n[0] &^ (4 | 8 | 16); {
	case button == 64 && last == 'M':
		kind = WheelUp
	case button == 65 && last == 'M':
		kind = WheelDown
	case button == 0 && last == 'M':
		kind = MousePress
	case button == 32 && last == 'M': // 32 is moving
		kind = MouseDrag
	case button == 0:
		kind = MouseRelease
	case button == 1 && last == 'M':
		kind = MiddlePress
	case button == 2 && last == 'M':
		kind = RightPress
	default:
		return Key{}, false
	}
	return Key{Kind: kind, Col: n[1] - 1, Row: n[2] - 1}, true
}

// final is the key named by the last byte of a CSI or SS3 sequence.
func final(c byte) (Kind, bool) {
	switch c {
	case 'A':
		return Up, true
	case 'B':
		return Down, true
	case 'C':
		return Right, true
	case 'D':
		return Left, true
	case 'H':
		return Home, true
	case 'F':
		return End, true
	}
	return 0, false
}
