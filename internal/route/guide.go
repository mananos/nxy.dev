package route

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/domain"
)

//go:embed guide.md
var rules string

// Guide words the ChooseRoute step: the rules, then what to do: decide without asking, say the road in
// one line, and record it.
func Guide(f domain.Feature, exe string) string {
	var b strings.Builder
	b.WriteString("Next: choose the road without asking the user. You may take one bounded look (up to 3 calls) to decide.\n")
	b.WriteString(strings.TrimSpace(rules) + "\n")
	b.WriteString("Tell the user in ONE line which road you take and why; they can answer \"completo\" or \"rápido\" to change it (then record that with the same command).\n")
	fmt.Fprintf(&b, "Then run exactly `\"%s\" feature route small|large --why \"<motivo>\" --feature %s` as its own Bash call: small if the three criteria hold, large otherwise; nxy prints the next step.", exe, f.ID)
	return b.String()
}

// QuickGuide words the EditInline step: the small road, edited by the main thread.
func QuickGuide(f domain.Feature, exe string) string {
	var b strings.Builder
	b.WriteString("Next: small road; edit directly, no planner and no batches. If a test applies, write it and see it fail first; then run the specific test and the affected ones once. Update inline the docs that name the change.\n")
	fmt.Fprintf(&b, "If the change grows or a risk item shows up, switch to the full flow: run exactly `\"%s\" feature route large --why \"<motivo>\" --feature %s`; what you did is the starting point of the plan.\n", exe, f.ID)
	fmt.Fprintf(&b, "When done, run exactly `\"%s\" feature done --risk \"Risk: none\" --feature %s` (or `--risk \"Risk: item N (motivo)\"`); add `--visual` if the change is purely visual (CSS, layout, styles): then tell the user to look at it, since no test covers it.", exe, f.ID)
	return b.String()
}
