package pi

import (
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
)

// searchNotices are the warnings of what will not work among the items.
func searchNotices(c chat.Chat) []string {
	var out []string
	for _, it := range c.Items {
		if it.Kind == chat.KindNotice && strings.Contains(it.Text, "no va a andar") {
			out = append(out, it.Level+": "+it.Text)
		}
	}
	return out
}

func TestSearchTools(t *testing.T) {
	const (
		rg    = "Falta ripgrep: la herramienta de buscar dentro de los archivos (grep) no va a andar. "
		fd    = "Falta fd: la herramienta de buscar archivos por nombre (find) no va a andar. "
		how   = "Para instalarlo:\n" + chat.Command
		after = "\nDespués abrí nxy shell en una terminal nueva."
	)
	for _, tc := range []struct {
		goos, manager, rg, fd string
	}{
		{"windows", "", "winget install BurntSushi.ripgrep.MSVC", "winget install sharkdp.fd"},
		{"darwin", "", "brew install ripgrep", "brew install fd"},
		{"linux", "apt", "sudo apt install ripgrep", "sudo apt install fd-find"},
		{"linux", "dnf", "sudo dnf install ripgrep", "sudo dnf install fd-find"},
		{"linux", "pacman", "sudo pacman -S ripgrep", "sudo pacman -S fd"},
		{"linux", "zypper", "sudo zypper install ripgrep", "sudo zypper install fd"},
		{"linux", "apk", "sudo apk add ripgrep", "sudo apk add fd"},
		{"linux", "", "https://github.com/BurntSushi/ripgrep#installation", "https://github.com/sharkdp/fd#installation"},
		{"freebsd", "", "https://github.com/BurntSushi/ripgrep#installation", "https://github.com/sharkdp/fd#installation"},
	} {
		// a page is not a command, and is not said as one
		say := how
		if strings.HasPrefix(tc.rg, "https:") {
			say = "Cómo instalarlo está en:\n" + chat.Command
		}
		for _, one := range []struct {
			missing []string
			want    string
		}{
			{[]string{"rg"}, rg + say + tc.rg + after},
			{[]string{"fd"}, fd + say + tc.fd + after},
			{[]string{"rg", "fd"}, rg + say + tc.rg + "\n" + fd + say + tc.fd + after},
			{nil, ""},
		} {
			if got := searchNotice(es, tc.goos, tc.manager, one.missing); got != one.want {
				t.Errorf("%s %s %v:\n%q\nwant\n%q", tc.goos, tc.manager, one.missing, got, one.want)
			}
		}
	}

	// turn sends a message and waits for the turn to end
	turn := func(c *client, message string) {
		t.Helper()
		c.send(message)
		ended := c.count(chat.TurnEnded)
		c.until(func(e chat.Event) bool { return e.Type == chat.TurnEnded && c.count(chat.TurnEnded) > ended })
	}
	missing := []string{fakeModeVar + "=sin programas"}
	told := &Told{}

	c := open(t, Options{Env: missing, Told: told})
	turn(c, "decí hola")
	if got := searchNotices(c.chat); len(got) != 1 || !strings.HasPrefix(got[0], "warning: "+rg) || !strings.Contains(got[0], fd) {
		t.Fatalf("notices = %q", got)
	}
	turn(c, "caete")
	turn(c, "decí hola") // launches again
	if n := len(c.launches()); n != 2 {
		t.Fatalf("%d launches", n)
	}
	if got := searchNotices(c.chat); len(got) != 1 {
		t.Errorf("after launching again: %q", got)
	}

	other := open(t, Options{Env: missing, Told: told})
	turn(other, "decí hola")
	if got := searchNotices(other.chat); len(got) != 0 {
		t.Errorf("already told in this shell: %q", got)
	}

	alone := open(t, Options{Env: missing})
	turn(alone, "decí hola")
	if got := searchNotices(alone.chat); len(got) != 1 {
		t.Errorf("another shell: %q", got)
	}
}
