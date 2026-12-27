package render

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/words"
)

// What is answered by choosing is drawn the same way wherever it is: the options
// where the box of messages was, the chosen one marked, and the keys under them.

// chosenLead goes before what is chosen.
var chosenLead = span{"› ", live}

// aboutGap are the cells between an option and what is said of it.
const aboutGap = "   "

// optionRows are the rows of the options, the chosen one, from 0, marked and in
// bold, with a stripe behind it where there are colors; -1 marks none. from and
// to are the rows of the chosen one, and tallest the rows of the longest. about
// is what is said of each, beside it or, without room, under it.
func optionRows(options []string, chosen, width int, noColor bool, about ...string) (out []row, from, to, tallest int) {
	for i, o := range options {
		lead, st := span{"  ", plain}, plain
		if i == chosen {
			lead, st = chosenLead, bold
		}
		said := line{spans: []span{lead, {o, st}}, hang: 2}
		var under []row
		if i < len(about) && about[i] != "" {
			if Width(lead.text+o+aboutGap+about[i]) <= width {
				said.spans = append(said.spans, span{aboutGap, plain}, span{about[i], dim})
			} else {
				under = wrap(line{spans: []span{{"    ", plain}, {about[i], dim}}, hang: 4}, width, noColor)
			}
		}
		rows := append(wrap(said, width, noColor), under...)
		tallest = max(tallest, len(rows))
		if i == chosen {
			from, to = len(out), len(out)+len(rows)
			if !noColor {
				rows = striped(rows, selectedBehind, width)
			}
		}
		out = append(out, rows...)
	}
	return out, from, to, tallest
}

// following are at most most of the rows of the options, in a window that
// follows the chosen one, which is in the rows from from to to.
func following(rows []row, from, to, most int) []row {
	shown, _ := window(rows, max(min(to-1, from+most-1), 0), most)
	return slices.Clip(shown)
}

// optionKeys are the keys that choose among options, as keyRow takes them.
func optionKeys(w *words.Words) string { return w.Say("shell.ask.keys") }
