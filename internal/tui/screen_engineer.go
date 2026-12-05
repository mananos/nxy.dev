package tui

import (
	"fmt"
	"strings"

	"github.com/mananos/nxy.dev/v2/internal/views"
)

func init() { register(engineerScreen{}) }

type engineerScreen struct{}

func (engineerScreen) id() string                     { return "ingeniero" }
func (engineerScreen) section() string                { return "inicio" }
func (engineerScreen) crumb(_ *state, r route) string { return r.key + " › Ingeniero" }

func (engineerScreen) keys(st *state, r route) []hint {
	enter := hint{"enter", "guarda la elección"}
	if e := st.data.Engineer[r.key]; e != nil && e.AskID != "" {
		enter = hint{"enter", "elegir"}
	}
	h := []hint{{"↑↓", "opción"}, enter, {"h", "cómo es hoy"}, {"c", "qué elegiría Claude"}, {"v", "ver dibujo"}, {"←→", "bifurcación"}}
	if e := st.data.Engineer[r.key]; e != nil && len(e.Agenda) > 0 {
		if i := st.engSel(r, e); len(e.Agenda[i].Reopen.Argv) > 0 {
			h = append(h, hint{"r", "reabrir"})
		}
	}
	return h
}

// engSel is the agenda chip the user walked to with ←→; the current fork until they walk.
func (st *state) engSel(r route, e *views.Engineer) int {
	if n := st.cur[r.ckey()+"#a"]; n > 0 {
		return min(n-1, max(len(e.Agenda)-1, 0))
	}
	for i, f := range e.Agenda {
		if f.ID == e.Current {
			return i
		}
	}
	return 0
}

// engFlag is a toggle of the screen kept in the cursor map ("#h" today, "#c" Claude's opinion).
func (st *state) engFlag(r route, name string) bool { return st.cur[r.ckey()+"#"+name] == 1 }

func (st *state) engToggle(r route, name string) {
	k := r.ckey() + "#" + name
	st.cur[k] = 1 - st.cur[k]
}

func (st *state) engCursor(r route, e *views.Engineer) int {
	return min(max(st.cursor(r), 0), max(len(e.Options)-1, 0))
}

// engAgenda is the forks as joined labels, wrapped to w cells.
func engAgenda(e *views.Engineer, w int, sel int) []line {
	var out []line
	var row line
	for i, f := range e.Agenda {
		var sep, chipSeg line
		if i > 0 {
			sep = L(T(" ── ", tSb))
			if f.Status != views.ForkPending { // the way already walked is drawn thick
				sep = L(T(" ━━ ", tAc))
			}
		}
		switch f.Status {
		case views.ForkDecided:
			chipSeg = L(S(" ✓ "+f.Title+" ", "ch-mute"))
			if i == sel {
				chipSeg = accent("✓ " + f.Title)
			}
		case views.ForkCurrent:
			chipSeg = accent("● " + f.Title)
		default:
			chipSeg = L(S(" "+f.Title+" ", "ch-off"))
		}
		if len(row) > 0 && lw(row)+lw(sep)+lw(chipSeg) > w {
			out = append(out, row)
			row, sep = nil, nil
		}
		row = L(row, sep, chipSeg)
	}
	if len(row) > 0 {
		out = append(out, row)
	}
	return out
}

// engDiagram draws a diagram in d2 color; without drawn lines it shows the source.
func engDiagram(d views.Diagram, w int) []line {
	if rows := diagFit(d, w); rows != nil {
		out := make([]line, len(rows))
		for i, s := range rows {
			out[i] = fit(L(T(s, tD2)), w)
		}
		return out
	}
	msg := "d2 no está: instalalo desde Config o poné su ruta en NXY_D2_PATH"
	switch {
	case len(d.Lines) > 0 || len(d.Right) > 0:
		msg = fmt.Sprintf("el dibujo pide %d columnas y hay %d: apretá v para verlo en pantalla completa", diagMinWidth(d), w)
	case d.Problem == "error":
		msg = "el dibujo tiene un error: " + strings.Join(strings.Fields(d.Error), " ")
	case d.Problem == "slow":
		msg = "d2 tardó: se reintenta solo"
	}
	return []line{fit(L(T(msg, tSb)), w)}
}

// diagFit is the drawing (down, else right) that fits w columns; nil when none does.
func diagFit(d views.Diagram, w int) []string {
	for _, rows := range [][]string{d.Lines, d.Right} {
		if len(rows) > 0 && rowsWidth(rows) <= w {
			return rows
		}
	}
	return nil
}

// diagMinWidth is the width of the narrowest drawing of a diagram.
func diagMinWidth(d views.Diagram) int {
	m := 0
	for _, rows := range [][]string{d.Lines, d.Right} {
		if n := rowsWidth(rows); n > 0 && (m == 0 || n < m) {
			m = n
		}
	}
	return m
}

// rowsWidth is the width of the widest drawn line.
func rowsWidth(rows []string) int {
	m := 0
	for _, s := range rows {
		if n := lw(L(T(s, tD2))); n > m {
			m = n
		}
	}
	return m
}

func (engineerScreen) view(st *state, r route, w int) ([]line, int) {
	e := st.data.Engineer[r.key]
	if e == nil {
		return st.missing("engineer/"+r.key, "No hay ingeniero de "+r.key+".", w), 0
	}
	aw := w - 4 // width of the blocks
	cur := st.engCursor(r, e)

	// title: chip "ingeniero" in place of the state, stepper under it
	f := e.Feature
	var names []string
	for _, x := range f.Repos {
		names = append(names, x.Name)
	}
	meta := []string{strings.Join(names, " + "), durText(f.ElapsedMs), costText(f.CostUSD, f.CostEstimated)}
	l1 := lr(L(T("←", tMu), "   ", B(f.Title, ""), "   ", T(f.ID, tSb)), accent("ingeniero"), aw-6)
	l2 := L("    ", T(strings.Join(nonEmpty(meta...), " · "), tMu))
	out := []line{nil}
	out = append(out, indent(block([]line{l1, l2}, aw, tBg1, 3), 2)...)
	out = append(out, nil, L("  ", stepper(f.Stage, f.StageDetail)), nil)
	sel := -1
	if len(e.Agenda) > 0 {
		sel = st.engSel(r, e)
	}
	for _, l := range engAgenda(e, aw, sel) {
		out = append(out, L("  ", l))
	}
	if sel >= 0 && e.Agenda[sel].Status == views.ForkDecided {
		s := e.Agenda[sel]
		txt := s.Choice
		if len(s.Reopen.Argv) > 0 {
			txt += " · r reabrir"
		}
		out = append(out, L("  ", T(s.ID+" decidida: ", tSb), T(txt, tDone)))
	}
	out = append(out, nil)

	// the current fork
	n, of := 0, len(e.Agenda)
	title := ""
	for i, a := range e.Agenda {
		if a.ID == e.Current {
			n, title = i+1, a.Title
		}
	}
	two := w >= 100
	lwid, rwid := aw, aw
	if two {
		lwid = 46
		rwid = aw - lwid - 2
		if cur < len(e.Options) {
			d := e.Options[cur].Diagram
			if st.engFlag(r, "h") {
				d = e.Today
			}
			if diagFit(d, rwid-6) == nil && diagMinWidth(d) > 0 {
				two = false
				lwid, rwid = aw, aw
			}
		}
	}
	li := lwid - 6

	head := []line{
		L(heading(title)),
		L(T(fmt.Sprintf("bifurcación %d de %d · %s", n, of, pickedText(e)), tSb)),
	}
	if e.Question != "" {
		head = append(head, nil)
		for _, s := range wrap(e.Question, li) {
			head = append(head, L(T(s, tMu)))
		}
	}
	if e.Pending != "" {
		head = append(head, nil, L(T("propuesta esperando en el chat:", tSb)))
		for _, s := range wrap(e.Pending, li) {
			head = append(head, L(T(s, tDone)))
		}
	}
	left := block(append(head, nil), lwid, tBg1, 3)
	focus := len(out) + len(left)
	for i, o := range e.Options {
		mark := "  "
		if i == cur {
			mark = "▸ "
			focus = len(out) + len(left)
		}
		row := L(T(mark, tAc), S(" "+o.Key+" ", "ch-mute"), "  ")
		lab := T(o.Label, "")
		if i == cur {
			lab.Bold = true
		}
		sum := L("       ", T(o.Summary, tMu))
		if e.Picked != "" && o.Label == e.Picked {
			sum = L("       ", T("✓ elegida", tDone), T(" · "+o.Summary, tMu))
		}
		left = append(left, pick([]line{L(row, lab), sum}, lwid, tBg1, i == cur, 3)...)
	}
	tail := []line{nil, L(S(" ? ", "ch-off"), "  ", T(e.Other, tSb)), nil}
	if st.engFlag(r, "c") && e.Opinion != "" {
		tail = append(tail, paras(L(B("Claude", tAc), "  "), e.Opinion, li, 8)...)
	} else {
		tail = append(tail, L(keycap("c"), "  ", T("qué elegiría Claude", tMu)))
	}
	tail = append(tail, nil)
	left = append(left, block(tail, lwid, tBg1, 3)...)

	// the option under the cursor, or how it is today
	var right []line
	if cur < len(e.Options) {
		o := e.Options[cur]
		ri := rwid - 6
		if st.engFlag(r, "h") {
			right = []line{
				lr(L(heading("Así es hoy")), L(S(" "+o.Key+" ", "ch-off"), " ", accent("hoy")), ri),
				nil,
			}
			right = append(right, engDiagram(e.Today, ri)...)
			right = append(right, nil, L(T("lo que hay en el repo ahora, sin ninguna opción aplicada", tMu)))
		} else {
			right = []line{
				lr(L(B(o.Key, tAc), "  ", B(o.Label, "")), L(accent(o.Key), " ", S(" hoy ", "ch-off")), ri),
				nil,
			}
			right = append(right, engDiagram(o.Diagram, ri)...)
			right = append(right, nil)
			for _, p := range o.Pros {
				right = append(right, paras(L(T("+ ", tDone)), p, ri, 2)...)
			}
			for _, c := range o.Cons {
				right = append(right, paras(L(T("− ", tFail)), c, ri, 2)...)
			}
			if o.Touches != "" {
				right = append(right, paras(L(T("toca ", tSb)), o.Touches, ri, 5)...)
			}
		}
		right = block(append(right, nil), rwid, tBg1, 3)
	}

	if two {
		for _, l := range hcat([][]line{left, right}, []int{lwid, rwid}, 2) {
			out = append(out, L("  ", l))
		}
	} else {
		out = append(out, indent(left, 2)...)
		out = append(out, nil)
		out = append(out, indent(right, 2)...)
	}
	return out, focus
}

func pickedText(e *views.Engineer) string {
	if e.Picked != "" {
		return "elegida: " + e.Picked
	}
	return "ninguna elegida"
}

func (engineerScreen) key(st *state, r route, k string) intent {
	e := st.data.Engineer[r.key]
	if e == nil {
		return intent{}
	}
	cur := st.engCursor(r, e)
	switch k {
	case "up", "k":
		st.setCursor(r, max(cur-1, 0))
	case "down", "j":
		st.setCursor(r, min(cur+1, max(len(e.Options)-1, 0)))
	case "left", "right":
		if len(e.Agenda) > 0 {
			i := st.engSel(r, e)
			if k == "left" {
				i = max(i-1, 0)
			} else {
				i = min(i+1, len(e.Agenda)-1)
			}
			st.cur[r.ckey()+"#a"] = i + 1
		}
	case "r":
		if len(e.Agenda) > 0 {
			if a := e.Agenda[st.engSel(r, e)].Reopen; len(a.Argv) > 0 {
				return intent{toast: st.runAction(actionReq{label: a.Label, a: a, reloadOnErr: true,
					done: a.Label + ": Claude lo recibe en tu próximo mensaje"})}
			}
		}
	case "v":
		return intent{push: &route{screen: "diagrama", key: r.key, feature: "ingeniero"}}
	case "h":
		st.engToggle(r, "h")
	case "c":
		st.engToggle(r, "c")
	case "enter":
		if cur < len(e.Options) {
			o := e.Options[cur]
			if e.Pending != "" {
				return intent{toast: "hay una propuesta esperando: contestá Seguir debatiendo en el chat"}
			}
			if len(o.Action.Argv) == 0 {
				return intent{toast: "no hay bifurcación abierta para elegir"}
			}
			req := actionReq{label: "Elegir " + o.Key, a: o.Action, reloadOnErr: true}
			if e.AskID == "" {
				req.done = "guardada " + o.Key + ": Claude la recibe en tu próximo mensaje"
			}
			return intent{toast: st.runAction(req)}
		}
	}
	return intent{}
}
