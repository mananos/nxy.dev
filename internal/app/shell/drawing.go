package shell

import (
	"time"

	"github.com/mananos/nxy.dev/v2/internal/shell/render"
)

// drawing is what the screen is drawn with.
type drawing struct {
	painter    render.Painter
	pace       pace // of the text of the model
	cols, rows int
	painted    time.Time // when the last screen was drawn
}

// resize takes the size of the terminal and reports whether it changed.
func (d *drawing) resize(cols, rows int) bool {
	changed := cols != d.cols || rows != d.rows
	d.cols, d.rows = cols, rows
	return changed
}

// terminalSize is that of screen, or the usual one if it does not say.
func terminalSize(screen Screen) (cols, rows int) {
	cols, rows, err := screen.Size()
	if err != nil || cols <= 0 || rows <= 0 {
		return 80, 24
	}
	return cols, rows
}
