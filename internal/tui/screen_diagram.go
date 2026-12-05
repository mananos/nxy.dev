package tui

import (
	"github.com/mananos/nxy.dev/v2/internal/views"
)

func init() { register(diagramScreen{}) }

// diagramScreen shows one diagram on the whole screen. The route says where it comes from:
// feature is "plan" or "ingeniero" and key the feature, so a reload keeps the drawing.
type diagramScreen struct{}

func (diagramScreen) id() string                 { return "diagrama" }
func (diagramScreen) section() string            { return "inicio" }
func (diagramScreen) crumb(*state, route) string { return "Dibujo" }

func (diagramScreen) keys(*state, route) []hint {
	return []hint{{"←→", "de costado"}, {"↑↓", "desplazar"}, {"esc", "volver"}}
}

// diagramOf is the diagram the route points at; the engineer one follows the option under the
// cursor (or today when h is on).
func (st *state) diagramOf(r route) (views.Diagram, bool) {
	switch r.feature {
	case "plan":
		if p := st.data.Plans[r.key]; p != nil {
			return p.Diagram, true
		}
	case "ingeniero":
		if e := st.data.Engineer[r.key]; e != nil {
			er := route{screen: "ingeniero", key: r.key}
			if st.engFlag(er, "h") {
				return e.Today, true
			}
			if cur := st.engCursor(er, e); cur < len(e.Options) {
				return e.Options[cur].Diagram, true
			}
		}
	}
	return views.Diagram{}, false
}

// diagramRows is the narrower drawing of a diagram.
func diagramRows(d views.Diagram) []string {
	best := d.Lines
	if len(best) == 0 || (len(d.Right) > 0 && rowsWidth(d.Right) < rowsWidth(best)) {
		best = d.Right
	}
	return best
}

func (diagramScreen) view(st *state, r route, w int) ([]line, int) {
	d, ok := st.diagramOf(r)
	rows := diagramRows(d)
	if !ok || len(rows) == 0 {
		return []line{nil, L("  ", T("no hay dibujo para mostrar", tSb))}, 0
	}
	aw := w - 4
	x := min(max(st.cur[r.ckey()+"#x"], 0), max(rowsWidth(rows)-aw, 0))
	out := []line{nil}
	for _, s := range rows {
		rs := []rune(s)
		if x >= len(rs) {
			rs = nil
		} else {
			rs = rs[x:]
		}
		if len(rs) > aw {
			rs = rs[:aw]
		}
		out = append(out, L("  ", T(string(rs), tD2)))
	}
	return out, 0
}

// top scrolls by the offset the arrows set.
func (diagramScreen) top(st *state, r route, _, length, avail int) int {
	return min(max(st.cur[r.ckey()+"#y"], 0), max(length-avail, 0))
}

func (diagramScreen) key(st *state, r route, k string) intent {
	d, ok := st.diagramOf(r)
	rows := diagramRows(d)
	if !ok || len(rows) == 0 {
		return intent{}
	}
	const step = 8
	xk, yk := r.ckey()+"#x", r.ckey()+"#y"
	maxX := max(rowsWidth(rows)-(st.width-4), 0)
	maxY := max(len(rows)+1-max(st.height-4, 1), 0)
	switch k {
	case "left", "h":
		st.cur[xk] = max(st.cur[xk]-step, 0)
	case "right", "l":
		st.cur[xk] = min(st.cur[xk]+step, maxX)
	case "up", "k":
		st.cur[yk] = max(st.cur[yk]-1, 0)
	case "down", "j":
		st.cur[yk] = min(st.cur[yk]+1, maxY)
	}
	return intent{}
}
