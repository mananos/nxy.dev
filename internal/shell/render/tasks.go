package render

import (
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
)

// The list of tasks of the model is a section of the panel and, without one, the
// task in progress goes on the line of the box.

// tasksDone are how many tasks of the list are done.
func tasksDone(tasks []chat.Task) (n int) {
	for _, t := range tasks {
		if t.State == chat.TaskDone {
			n++
		}
	}
	return n
}

func activeTask(tasks []chat.Task) int {
	return slices.IndexFunc(tasks, func(t chat.Task) bool { return t.State == chat.TaskActive })
}

// tasksSection is the list: how many are done, those in one row, and then the
// one in progress and the ones left, a row each.
func tasksSection(v View, width int, noColor bool) section {
	tasks := v.Chat.Tasks
	if len(tasks) == 0 {
		return nil
	}
	look := looks(noColor)
	done := tasksDone(tasks)
	head := canvas.Cells(v.Words.Say("shell.tasks.title"), look(canvas.RGB(0xffffff), 0, true))
	count := canvas.Cells(v.Words.Say("shell.tasks.of", "number", done, "total", len(tasks)), look(canvas.Secondary, 0, false))
	out := section(ends(head, count, width))
	add := func(mark string, st canvas.Style, said string, text canvas.Style) {
		r := append(canvas.Cells(mark+" ", st), canvas.Cells(said, text)...)
		out = append(out, canvas.Truncate(r, width))
	}
	if done > 0 {
		add("✓", look(canvas.RGB(0x7fbf7f), 0, false), v.Words.Say("shell.tasks.done", "n", done), look(canvas.Secondary, 0, false))
	}
	if i := activeTask(tasks); i >= 0 {
		add("●", look(canvas.Yellow, 0, false), oneLine(tasks[i].Text), look(canvas.Text, 0, true))
	}
	for _, t := range tasks {
		if t.State == chat.TaskPending {
			faint := look(canvas.Faint, 0, false)
			add("○", faint, oneLine(t.Text), faint)
		}
	}
	return out
}

// fitTasks cuts the list, the last of the sections, to what is left of the panel
// under the others, and says how many tasks are not seen. The panel ends on the
// row plate, the one of the box, or with none, -1, over the box, on row at.
func fitTasks(v View, sections []section, at, plate, width int, noColor bool) []section {
	if len(v.Chat.Tasks) == 0 || len(sections) == 0 {
		return sections
	}
	room := plate
	if plate < 0 {
		room = at
	}
	room-- // the air over the sections
	last := len(sections) - 1
	for _, s := range sections[:last] {
		room -= len(s) + 1
	}
	list := sections[last]
	if room < 2 || len(list) <= room {
		return sections // the leash cuts what has no row
	}
	// the header and the note take a row each
	kept := room - 1
	done := tasksDone(v.Chat.Tasks)
	hidden := len(list) - kept
	if done > 0 && kept < 2 { // the row of those done is out too
		hidden += done - 1
	}
	note := canvas.Cells(v.Words.Say("shell.tasks.more", "n", hidden), looks(noColor)(canvas.Faint, 0, false))
	out := slices.Clone(sections)
	out[last] = append(slices.Clip(list[:kept]), canvas.Truncate(note, width))
	return out
}

// boxTask is what the line of the box says of the list, in at most width cells
// with took after it: the task in progress and its number. It is nil with a
// panel, which has the list, or with none in progress.
func boxTask(v View, width int, took []span) []span {
	i := activeTask(v.Chat.Tasks)
	if v.paneled || v.home || i < 0 || !v.Chat.Turn.Running || v.Chat.Compacting {
		return nil
	}
	number := "  " + v.Words.Say("shell.tasks.of", "number", i+1, "total", len(v.Chat.Tasks))
	room := width - Width(number)
	for _, s := range took {
		room -= Width(s.text)
	}
	var said string
	for _, c := range canvas.Truncate(canvas.Cells(oneLine(v.Chat.Tasks[i].Text), canvas.Style{}), max(room, 1)) {
		said += c.Text
	}
	return []span{{said, bold}, {number, dim}}
}
