package render

import (
	"strconv"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// Clean removes from a text of someone else everything that would give the
// terminal an order, as canvas.Clean does: tabs become spaces.
func Clean(s string) string { return canvas.Clean(s, "    ") }

// CleanReply is Clean for a text that goes elsewhere than the screen, where its
// tabs are kept: what the screen hides does not go with it.
func CleanReply(s string) string { return canvas.Clean(s, "\t") }

// visible is for a text that is going to run or be written: nothing is taken
// off it, and what would give the terminal an order is shown escaped, as "\x1b".
// "\n" and "\t" are left for Clean, and "\r\n" is a new line.
func visible(s string) string {
	s = strings.ToValidUTF8(s, "\ufffd")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out strings.Builder
	for _, r := range s {
		if r != '\n' && r != '\t' && (canvas.Control(r) || canvas.Reorders(r) || r == 0x2028 || r == 0x2029) {
			quoted := strconv.QuoteRune(r)
			out.WriteString(quoted[1 : len(quoted)-1])
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// oneLine is a text of someone else on a single line.
func oneLine(s string) string { return strings.Join(strings.Fields(Clean(s)), " ") }
