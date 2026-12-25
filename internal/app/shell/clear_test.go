package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

func TestCtrlCClears(t *testing.T) {
	hint := words.New("es").Say("shell.leave_hint")
	until := func(w *world, name string, ok func(string) bool) {
		t.Helper()
		for end := time.Now().Add(wait); !ok(w.frame()); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s:\n%s", name, w.frame())
			}
		}
	}
	w := start(t)
	w.type_("borrame")
	until(w, "written", func(s string) bool { return strings.Contains(s, "borrame") })
	w.type_("\x03")
	until(w, "erased", func(s string) bool { return !strings.Contains(s, "borrame") })
	if strings.Contains(w.frame(), hint) {
		t.Fatalf("erasing is not leaving:\n%s", w.frame())
	}
	w.stays()
	w.type_("\x1b[A")
	until(w, "among the ones before", func(s string) bool { return strings.Contains(s, "borrame") })
	w.type_("\x03")
	w.type_("\x03")
	until(w, "with nothing written it warns", func(s string) bool { return strings.Contains(s, hint) })
	w.stays()
	w.type_("\x03")
	w.leaves()
}

// A big paste is summed up in the box and sent whole.
func TestPasteIsSummedUp(t *testing.T) {
	big := strings.Repeat("x\n", 11) + "x"
	w := start(t)
	w.type_("\x1b[200~" + big + "\x1b[201~")
	w.expect(words.New("es").Say("shell.box.pasted_lines", "n", 12))
	w.type_("\r")
	w.gets(big)
}
