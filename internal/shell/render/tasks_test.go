package render

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// listed is a conversation at work with a list of tasks.
func listed(tasks ...chat.Task) chat.Chat {
	c := talked(36000)
	apply(&c, chat.Event{Type: chat.TurnStarted}, chat.Event{Type: chat.Tasks, Tasks: tasks})
	return c
}

func TestTasks(t *testing.T) {
	four := []chat.Task{
		{Text: "Leer el carrito", State: chat.TaskDone}, {Text: "Sumar la cantidad", State: chat.TaskDone},
		{Text: "Probar el envío gratis", State: chat.TaskActive}, {Text: "Actualizar el README", State: chat.TaskPending},
	}

	// with the panel: its own section, under that of the chat
	s, _ := drawn(t, View{Chat: listed(four...), Title: "Total del carrito"})
	got := s.text()
	mustContain(t, got, "├─ Tareas", "2 de 4", "✓ 2 hechas", "● Probar el envío gratis", "○ Actualizar el README",
		"├─ Total del carrito", "├─ grande")
	if strings.Index(got, "Total del carrito") > strings.Index(got, "Tareas") {
		t.Errorf("not under the chat:\n%s", got)
	}
	for _, not := range []string{"3 de 4", "Sumar la cantidad"} {
		if strings.Contains(got, not) {
			t.Errorf("%q is there:\n%s", not, got)
		}
	}

	// in another language, and one done
	s, _ = drawn(t, View{Words: words.New("en"), Chat: listed(four[1], four[2])})
	mustContain(t, s.text(), "Tasks", "1 of 2", "✓ 1 done")

	// without the panel, the one in progress goes on the line of the box
	for _, height := range []int{30, 8} {
		s, _ = drawn(t, View{Chat: listed(four...), Width: 80, Height: height})
		got = s.text()
		mustContain(t, got, "Probar el envío gratis  3 de 4")
		for _, not := range []string{"Tareas", "Actualizar el README"} {
			if strings.Contains(got, not) {
				t.Errorf("%d: %q is there:\n%s", height, not, got)
			}
		}
	}
	// a long one leaves its number on the line
	s, _ = drawn(t, View{Chat: listed(chat.Task{Text: strings.Repeat("larga ", 16), State: chat.TaskActive}), Width: 50, Height: 30})
	mustContain(t, s.text(), "…  1 de 1")

	// at rest, or with none in progress, the box says how it is
	rest := listed(four...)
	apply(&rest, chat.Event{Type: chat.TurnEnded, Result: chat.Done})
	for _, c := range []chat.Chat{rest, listed(four[0], four[3])} {
		s, _ = drawn(t, View{Chat: c, Width: 80, Height: 30})
		if strings.Contains(s.text(), " de 4") || strings.Contains(s.text(), " de 2") {
			t.Errorf("a task on the box:\n%s", s.text())
		}
	}

	// those that do not fit are counted, and the other sections stay
	var many []chat.Task
	for i := range 20 {
		many = append(many, chat.Task{Text: fmt.Sprintf("tarea %02d", i), State: chat.TaskPending})
	}
	many[19].State = chat.TaskActive
	s, _ = drawn(t, View{Chat: listed(many...), Title: "Total del carrito", Width: 130, Height: 24})
	got = s.text()
	mustContain(t, got, "├─ grande", "├─ Total del carrito", "quedan", "0 de 20", "● tarea 19", "tarea 00")
	shown := strings.Count(got, "○ tarea") + 1
	mustContain(t, got, fmt.Sprintf("… %d más", 20-shown))
}
