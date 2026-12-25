package terminal

import (
	"slices"
	"testing"
)

// holding makes the keyboard answer that only these keys are down.
func holding(t *testing.T, keys ...int) {
	t.Helper()
	was := keyHeld
	t.Cleanup(func() { keyHeld = was })
	keyHeld = func(key int) bool { return slices.Contains(keys, key) }
}

func TestShiftEnter(t *testing.T) {
	holding(t)
	const enter = 0x0d // VK_RETURN
	press := func(key uint16, c rune, control uint32) inputRecord {
		return inputRecord{eventType: keyEvent, keyDown: 1, repeat: 1, key: key, char: uint16(c), control: control}
	}
	typed := func(s string, control uint32) (out []inputRecord) {
		for _, c := range s {
			out = append(out, press(0, c, control))
		}
		return out
	}
	const shift, leftCtrl, capsLock = 0x10, 0x08, 0x80
	for _, c := range []struct {
		name string
		in   []inputRecord
		want string
	}{
		{"enter alone", []inputRecord{press(enter, '\r', 0)}, "\r"},
		{"shift+enter", []inputRecord{press(enter, '\r', shift)}, "\x1b[13;2u"},
		{"with a lock on", []inputRecord{press(enter, '\r', shift|capsLock)}, "\x1b[13;2u"},
		{"with ctrl too it is as before", []inputRecord{press(enter, '\r', shift|leftCtrl)}, "\r"},
		{"shift and a letter", []inputRecord{press('A', 'A', shift)}, "A"},
	} {
		if got := string((&reader{}).text(c.in)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	// inside a paste nothing changes, also when it comes in two reads
	r := &reader{}
	got := string(r.text(append(typed("\x1b[20", 0), typed("0~a", shift)...)))
	got += string(r.text([]inputRecord{press(enter, '\r', shift)}))
	got += string(r.text(typed("\x1b[201~", 0)))
	got += string(r.text([]inputRecord{press(enter, '\r', shift)}))
	if want := "\x1b[200~a\r\x1b[201~\x1b[13;2u"; got != want {
		t.Errorf("paste: %q, want %q", got, want)
	}
}

// TestShiftEnterAsItComes: the record the console really gives, with no key nor
// modifier, and the keyboard that says what is held.
func TestShiftEnterAsItComes(t *testing.T) {
	enter := []inputRecord{{eventType: keyEvent, keyDown: 1, repeat: 1, char: '\r'}}
	for _, c := range []struct {
		name string
		held []int
		want string
	}{
		{"without shift", nil, "\r"},
		{"with shift", []int{vkShift}, "\x1b[13;2u"},
		{"with ctrl and shift", []int{vkShift, vkControl}, "\r"},
		{"with alt and shift", []int{vkShift, vkMenu}, "\r"},
	} {
		t.Run(c.name, func(t *testing.T) {
			holding(t, c.held...)
			if got := string((&reader{}).text(enter)); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}

	// Shift+Insert leaves Shift held while the lines of the paste come
	holding(t, vkShift)
	typed := func(s string) (out []inputRecord) {
		for _, c := range s {
			out = append(out, inputRecord{eventType: keyEvent, keyDown: 1, repeat: 1, char: uint16(c)})
		}
		return out
	}
	const paste = "\x1b[200~a\rb\x1b[201~"
	if got := string((&reader{}).text(typed(paste))); got != paste {
		t.Errorf("paste: %q, want %q", got, paste)
	}
}
