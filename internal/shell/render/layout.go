package render

import (
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mananos/nxy.dev/v2/internal/chat"
	"github.com/mananos/nxy.dev/v2/internal/shell/canvas"
	"github.com/mananos/nxy.dev/v2/internal/words"
)

// Pane is what fills the main place of the screen, above the box: the
// conversation, or another view that takes its place.
type Pane interface {
	// Rows are what is shown of it on height rows of width cells: at most that
	// many.
	Rows(width, height int) [][]canvas.Cell
}

// Page is another view of the main place: a title and lines only to be read.
type Page struct {
	Words   *words.Words // of the keys
	NoColor bool         // NO_COLOR was asked for
	Title   string
	Lines   []string
	// Foot are the keys that go through it; empty says those of a list to be read.
	// With a question under it they go after those of the question.
	Foot string
	// Columns: a line with a tab is a key and what it does, one that starts with a
	// space is a note, and any other is the title of a group.
	Columns bool
	top     int // the first of the rows of Lines that is shown
}

// Scroll moves what is shown n rows down, or up if negative.
func (p *Page) Scroll(n int) { p.top = max(p.top+n, 0) }

// Rows are the lines from the one it is on: the title and the keys are of the
// frame it is in. All of them, without losing the place, if height is
// math.MaxInt.
func (p *Page) Rows(width, height int) [][]canvas.Cell {
	if height <= 0 {
		return nil
	}
	var out [][]canvas.Cell
	if p.Columns {
		out = p.columns(width)
	} else {
		for _, l := range p.Lines {
			for _, r := range wrap(text(oneLine(l), plain), width, p.NoColor) {
				out = append(out, r)
			}
		}
	}
	if height == math.MaxInt {
		return out
	}
	// going on past the end is not to be undone row by row
	p.top = max(min(p.top, len(out)-height), 0)
	return out[p.top:min(p.top+height, len(out))]
}

// columns are the rows of keys and what each does: the keys in a column of their
// own, cut between words, or over what they do where there is no room beside.
func (p *Page) columns(width int) (out [][]canvas.Cell) {
	longest, word := 0, 0
	for _, l := range p.Lines {
		if key, _, found := strings.Cut(l, "\t"); found {
			longest = max(longest, Width(oneLine(key)))
			for _, w := range strings.Fields(key) {
				word = max(word, Width(w))
			}
		}
	}
	// the column of the keys, with what is between them and what they do
	column := min(longest+helpGap, helpKeyMost, max(width*helpKeyPercent/100, word+helpGap), width-helpIndent)
	left, right := max(column-helpGap, 1), width-helpIndent-column
	gold := looks(p.NoColor)(canvas.Gold, 0, true)
	lit := theme(p.NoColor)[bold]
	blank := func(n int) []canvas.Cell { return canvas.Cells(strings.Repeat(" ", max(n, 0)), lit) }
	// add puts s after indent cells, in the rows its words take
	add := func(s string, st style, indent int) {
		for _, r := range wrap(text(oneLine(s), st), max(width-indent, 1), p.NoColor) {
			out = append(out, indented(r, indent))
		}
	}
	for _, l := range p.Lines {
		key, does, found := strings.Cut(l, "\t")
		switch {
		case found && right < helpRightLeast:
			add(key, bold, helpIndent)
			add(does, plain, 2*helpIndent)
		case found:
			keys := wrap(text(oneLine(key), bold), left, p.NoColor)
			said := wrap(text(oneLine(does), plain), right, p.NoColor)
			for i := range max(len(keys), len(said)) {
				// all of the column is as the key, for it to be one piece
				r := blank(helpIndent)
				if i < len(keys) {
					r = append(r, keys[i]...)
				}
				r = append(r, blank(helpIndent+column-row(r).width())...)
				if i < len(said) {
					r = append(r, said[i]...)
				}
				out = append(out, r)
			}
		case strings.HasPrefix(l, " "):
			add(strings.TrimSpace(l), plain, helpIndent)
		default: // the title of a group
			out = append(out, nil)
			from := len(out)
			add(l, bold, 0)
			for _, r := range out[from:] { // in the gold of the sections
				for i := range r {
					r[i].Style = gold
				}
			}
		}
	}
	return out
}

// compose puts head at the top of a screen, main under it and below at the
// bottom. at is the row where below starts, and room the rows main has.
func compose(head []row, main Pane, below []row, width, height int) (out [][]canvas.Cell, at, room int) {
	at = max(height-len(below), 0)
	out = make([][]canvas.Cell, at, at+len(below))
	top := min(len(head), at)
	for i := range top {
		out[i] = head[i]
	}
	room = at - top
	copy(out[top:], main.Rows(width, room))
	for _, r := range below {
		out = append(out, r)
	}
	return out, at, room
}

// talk is the conversation as a Pane. It keeps the rows already cut of what will
// not change.
type talk struct {
	words   *words.Words
	noColor bool
	chat    chat.Chat
	current string    // the id of the question that is being answered
	now     time.Time // by which what is running is timed

	from  int        // the items before it are not shown, only told of
	ends  []turnEnd  // of the turns that did not finish well, in order
	ended *chat.Turn // the last of those taken
	// offer is the end, plus one, that tells the key to try again, 0 if none
	offer int
	cut   map[int]cutItem
	// streams are the texts that may still grow, by item
	streams map[int]*stream
	// asks follows the questions that are open, and open are those, by item
	asks chat.OpenQuestions
	open []int
	// sizes are the rows of the first counted blocks, on sized cells and with
	// shownFrom items not shown; those from fresh on may have changed
	sizes                            heights
	sized, shownFrom, counted, fresh int
	// guessed are the rows reckoned for those not cut
	guessed map[int]guess
	// coming: the last item of chat is a message on its way, which the
	// conversation does not have yet
	coming bool

	// up is the first row shown, nil while the end is followed; seen is up to
	// where the person has had the conversation in front.
	up   *place
	seen place

	shown []place    // what is on each row of the last Rows
	mark  *selection // what the mouse is marking

	opened folds
	find   *finding // the search under way, nil if none
	// said are the texts searched, folded, of the items that will not change: to
	// make them again with each letter is what a long conversation would feel
	said map[int][][]rune
	// live is from where the items are drawn as those of a turn that goes on: it
	// stays behind while the person reads above or marks
	live int
}

// scene is what the items are drawn with.
func (t *talk) scene() scene {
	return scene{words: t.words, chat: t.chat, current: t.current, from: t.from, now: t.now, open: t.opened, live: t.live}
}

// endsAt are the lines of the end e, without the advice to try again if its key
// does not do it now.
func (t *talk) endsAt(e int) []line {
	if t.offer == e+1 {
		return t.ends[e].lines
	}
	return slices.DeleteFunc(slices.Clone(t.ends[e].lines), func(l line) bool { return l.retry })
}

// offering says whether the last turn can be tried again with a key.
func (t *talk) offering(retryable bool) {
	offer := 0
	if retryable && t.ended != nil {
		offer = len(t.ends)
	}
	if offer == t.offer {
		return
	}
	for _, e := range []int{t.offer, offer} { // what was measured of them changed
		if e > 0 && e <= len(t.ends) {
			t.fresh = min(t.fresh, 2*t.ends[e-1].at)
		}
	}
	t.offer = offer
}

// over is up to where the items are of turns that are over.
func (t *talk) over() int {
	if t.chat.Turn.Running {
		return t.chat.Turn.Start
	}
	return len(t.chat.Items)
}

// shrink makes smaller the edits of the turns that ended, unless that would move
// what the person is reading or marking.
func (t *talk) shrink() {
	to := t.over()
	if t.up != nil || t.mark != nil || to <= t.live {
		return
	}
	for i := t.live; i < to; i++ {
		if t.chat.Items[i].Kind == chat.KindTool && stepOf(t.chat, i).card() {
			delete(t.cut, i)
			t.fresh = min(t.fresh, 2*i+1)
		}
	}
	t.live = to
}

// refold changes what is opened, on width cells: what is drawn is cut again, and
// what was on top stays there.
func (t *talk) refold(change func(*folds), width int) {
	unread := t.unseen(width) > 0
	change(&t.opened)
	t.cut, t.guessed, t.mark, t.sized = nil, nil, nil, 0
	if t.up == nil {
		return
	}
	t.up.row = min(t.up.row, max(len(t.block(t.up.block, width))-1, 0))
	if !unread { // what was opened is not new
		t.seen = t.end(width)
	}
}

// place is a row of the conversation, told by what is on it and not by where it
// falls on the screen: a row of one of its blocks. Item i is block 2i+1, how
// the turns after the first i items ended is block 2i, and what is said of the
// items that are not shown is the one before the first.
type place struct{ block, row int }

// turnEnd is what is said of the end of a turn, after the first at items.
type turnEnd struct {
	at    int
	lines []line
}

type cutItem struct {
	width int
	rows  []row
}

// guess are the rows reckoned for an item, on width cells, when its text was of
// size bytes.
type guess struct{ width, size, rows int }

// note takes notice of the conversation as it is now: how a turn ended stays
// after the next one starts.
func (t *talk) note(c chat.Chat) {
	if len(c.Items) < t.from {
		*t = talk{words: t.words, noColor: t.noColor}
	}
	t.chat, t.coming = c, false
	t.open = t.asks.Of(c)
	if c.Turn.Running {
		t.ended = nil
		return
	}
	if t.ended != nil && *t.ended == c.Turn {
		return
	}
	_, again := lastAsked(c)
	if l := endLines(t.words, c.Turn, again); l != nil {
		turn := c.Turn
		t.ends, t.ended = append(t.ends, turnEnd{len(c.Items), l}), &turn
	}
}

// expect adds to what is drawn of c, already noted, a message on its way, given
// at at, and returns it with it: as the last block, in a turn that runs. What is
// drawn of it is not kept, as another item takes its place.
func (t *talk) expect(c chat.Chat, sent Sending) chat.Chat {
	if !c.Turn.Running {
		c.Turn = chat.Turn{Running: true, Start: len(c.Items), Began: sent.At}
	}
	said := chat.Item{Kind: chat.KindUser, Text: sent.Text, Images: sent.Images, Began: sent.At}
	c.Items = append(slices.Clip(c.Items), said)
	t.chat, t.coming = c, true
	return c
}

// earlier is what is said of the items that are not shown.
func (t *talk) earlier() line {
	return text(t.words.Say("shell.earlier", "n", t.from), dim)
}

// item is the rows of item i.
func (t *talk) item(i, width int) []row {
	if kept, ok := t.cut[i]; ok && kept.width == width {
		return kept.rows
	}
	settled := t.settled(i)
	if !settled && t.chat.Items[i].Kind == chat.KindText {
		return t.streaming(i, width)
	}
	out := wrapAll(margined(itemLines(t.scene(), i)), width, t.noColor)
	if settled {
		if t.cut == nil {
			t.cut = map[int]cutItem{}
		}
		t.cut[i] = cutItem{width, out}
		delete(t.streams, i)
		if width == t.sized && 2*i+1 < t.counted {
			t.sizes.set(2*i+1, len(out))
		}
	}
	return out
}

// settled reports whether item i is always drawn the same from now on: it will
// not change, nor will the permission asked for it.
func (t *talk) settled(i int) bool {
	it := t.chat.Items[i]
	switch {
	// with a message on its way, neither it nor what it seems to close is settled
	case t.coming && (it.Open || i == len(t.chat.Items)-1):
		return false
	case !final(t.chat, i):
		return false
	case it.Kind == chat.KindQuestion:
		return !it.Open
	case it.Kind == chat.KindTool:
		k := permissionOf(t.chat, i)
		// one of the turn that goes on may still be joined by the next ones
		if t.chat.Turn.Running && i >= t.chat.Turn.Start && stepOf(t.chat, i).joins() {
			return false
		}
		return !it.Open && (k < 0 || !t.chat.Items[k].Open)
	}
	return true
}

// first and last are the blocks of the conversation.
func (t *talk) first() int {
	if t.from > 0 {
		return 2*t.from - 1
	}
	return 0
}

func (t *talk) last() int { return 2 * len(t.chat.Items) }

// block are the rows of block b.
func (t *talk) block(b, width int) []row {
	i := b / 2
	switch {
	case b < 2*t.from:
		return wrapAll(margined([]line{t.earlier()}), width, t.noColor)
	case b%2 == 1:
		if i >= len(t.chat.Items) { // it was a message on its way, gone since
			return nil
		}
		return t.item(i, width)
	}
	var out []row
	e, _ := slices.BinarySearchFunc(t.ends, i, func(end turnEnd, i int) int { return end.at - i })
	for ; e < len(t.ends) && (t.ends[e].at == i || i == len(t.chat.Items)); e++ {
		out = append(out, wrapAll(margined(t.endsAt(e)), width, t.noColor)...)
	}
	return out
}

// end is the place after the last row.
func (t *talk) end(width int) place {
	b := t.last()
	for b > t.first() && len(t.block(b, width)) == 0 {
		b--
	}
	return place{b, len(t.block(b, width))}
}

// back is the place n rows before p, or the start of the conversation.
func (t *talk) back(p place, n, width int) place {
	for n > p.row && p.block > t.first() {
		n -= p.row
		p.block--
		p.row = len(t.block(p.block, width))
	}
	p.row = max(p.row-n, 0)
	return p
}

// forth is the place n rows after p, or the end of the conversation.
func (t *talk) forth(p place, n, width int) place {
	for {
		rows := len(t.block(p.block, width))
		if p.row+n < rows || p.block >= t.last() {
			p.row = min(p.row+n, rows)
			return p
		}
		n -= max(rows-p.row, 0)
		p.block, p.row = p.block+1, 0
	}
}

// after are the rows from p to the end, counted up to most.
func (t *talk) after(p place, width, most int) int {
	n := 0
	for b := p.block; b <= t.last() && n < most; b++ {
		rows := len(t.block(b, width))
		if b == p.block {
			rows = max(rows-p.row, 0)
		}
		n += rows
	}
	return min(n, most)
}

// around are the rows of the conversation over and under those of the last Rows.
// What has been cut counts as it is, and the rest is reckoned: all of it is not
// cut to know how long it is.
func (t *talk) around(width int) (above, below int) {
	k := slices.IndexFunc(t.shown, func(p place) bool { return p.block >= 0 })
	if k < 0 {
		return 0, 0
	}
	top, bottom := t.shown[k], t.shown[len(t.shown)-1]
	t.count(width)
	above = top.row + t.sizes.before(top.block) - t.sizes.before(t.first())
	if t.up != nil { // else the end is in view
		below = max(len(t.block(bottom.block, width))-bottom.row-1, 0)
		below += t.sizes.before(t.last()+1) - t.sizes.before(bottom.block+1)
	}
	return above, below
}

// count brings sizes up to date: only the blocks that are new or may have
// changed since the last time are measured.
func (t *talk) count(width int) {
	if width != t.sized || t.from != t.shownFrom {
		t.sizes, t.sized, t.shownFrom, t.counted, t.fresh = heights{}, width, t.from, 0, 0
	}
	n := t.last() + 1
	for b := min(t.fresh, t.counted); b < n; b++ {
		t.sizes.set(b, t.tall(b, width))
	}
	for b := n; b < t.counted; b++ { // of a message on its way, gone since
		t.sizes.set(b, 0)
	}
	// how the turn ends goes after all, and what is of the turn may change
	t.counted, t.fresh = n, n-1
	if t.chat.Turn.Running {
		t.fresh = min(2*t.chat.Turn.Start, t.fresh)
	}
}

// tall are the rows of block b: those it was cut in, or about as many as it
// would be.
func (t *talk) tall(b, width int) int {
	i := b / 2
	switch {
	case b < 2*t.from:
		return 1
	case b%2 == 0:
		n := 0
		e, _ := slices.BinarySearchFunc(t.ends, i, func(end turnEnd, i int) int { return end.at - i })
		for ; e < len(t.ends) && (t.ends[e].at == i || i == len(t.chat.Items)); e++ {
			n += len(t.endsAt(e))
		}
		return n
	case i >= len(t.chat.Items):
		return 0
	}
	if kept, ok := t.cut[i]; ok && kept.width == width {
		return len(kept.rows)
	}
	if s, ok := t.streams[i]; ok && s.width == width {
		return s.tall
	}
	it := t.chat.Items[i]
	if g, ok := t.guessed[i]; ok && g.width == width && g.size == len(it.Text) {
		return g.rows
	}
	n := reckoned(it, width-talkMargin, t.opened.thought || t.opened.one == i+1, t.opened.unfolded(i))
	if i > 0 && n > 0 {
		n++ // the room before it
	}
	if t.guessed == nil {
		t.guessed = map[int]guess{}
	}
	t.guessed[i] = guess{width, len(it.Text), n}
	return n
}

// reckoned are about the rows of an item on width cells, told by its text alone
// and by whether what was thought, or what is long, is opened.
func reckoned(it chat.Item, width int, thought, long bool) int {
	head := 0 // the rows over its text
	switch it.Kind {
	case chat.KindThinking:
		switch {
		case blankThought(it):
			return 0
		case !thought:
			return 1
		}
		head = 1
	case chat.KindTool:
		if places := placesOf(it); len(places) > 0 { // its row and them
			shown := len(places)
			if !long && shown > outputLines+1 {
				shown = outputLines + 1 // with the notice of the rest
			}
			return 1 + shown
		}
		if !long {
			if o := unread(it); o != nil { // its row, the lines shown and the notice
				return 2 + len(o.Shown)
			}
			return 1
		}
		head = 1
	case chat.KindCompacted:
		if !long {
			return 1
		}
		head = 1
	case chat.KindQuestion:
		return 1
	}
	text := strings.Trim(it.Text, "\n")
	if text == "" {
		return head
	}
	n, width := head, max(width, 1)
	for l := range strings.SplitSeq(text, "\n") {
		n += max((utf8.RuneCountInString(l)+width-1)/width, 1)
	}
	if it.Kind == chat.KindUser {
		// the rows over and under what was said, and those of its images
		n += 2 + sentRows(it.Images, width)
	}
	return n
}

// scroll moves what is shown n rows down, or up if negative, on a screen where
// the conversation has height rows. Down to the end it is followed again.
func (t *talk) scroll(n, width, height int) {
	if height <= 0 || t.words == nil {
		return
	}
	var p place
	switch {
	case t.up != nil:
		p = *t.up
	case n < 0 && t.after(place{block: t.first()}, width, height+1) > height:
		t.seen = t.end(width)
		p = t.back(t.seen, height, width)
	default:
		return // all of it is seen, or it is at the end already
	}
	if n < 0 {
		p = t.back(p, -n, width)
	} else {
		p = t.forth(p, n, width)
	}
	if t.up = &p; t.after(p, width, height+1) <= height {
		t.up = nil
	}
}

// unseen are the rows that came after what the person has had in front.
func (t *talk) unseen(width int) int {
	if t.up == nil {
		return 0
	}
	return t.after(t.seen, width, math.MaxInt)
}

// held are the height rows from the place it was left on.
func (t *talk) held(width, height int) [][]canvas.Cell {
	var out [][]canvas.Cell
	t.shown = t.shown[:0]
	b, skip := t.up.block, t.up.row
	for ; b <= t.last() && len(out) < height; b++ {
		rows := t.block(b, width)
		from := min(skip, len(rows))
		to := min(len(rows), from+height-len(out))
		for k, r := range rows[from:to] {
			out = append(out, r)
			t.shown = append(t.shown, place{b, from + k})
		}
		skip = 0
		if b > t.seen.block || b == t.seen.block && to > t.seen.row {
			if to > 0 {
				t.seen = place{b, to}
			}
		}
	}
	return out
}

// Rows are the end of the conversation, or what is on the place it was left on.
func (t *talk) Rows(width, height int) [][]canvas.Cell {
	t.shown = t.shown[:0]
	if height <= 0 {
		return nil
	}
	if t.up != nil {
		if t.after(*t.up, width, height) >= height {
			return t.held(width, height)
		}
		t.up = nil // what there is left fits: it is the end
	}
	t.shrink()
	// from the end, only as much as it takes to know that there is more
	var blocks [][]row
	var of []int // the block of each of them
	n, e := 0, len(t.ends)-1
	add := func(b int, rows []row) { blocks, of, n = append(blocks, rows), append(of, b), n+len(rows) }
	for i := len(t.chat.Items); i >= t.from && n <= height; i-- {
		for ; e >= 0 && t.ends[e].at >= i; e-- {
			add(2*t.ends[e].at, wrapAll(margined(t.endsAt(e)), width, t.noColor))
		}
		if i > t.from {
			add(2*i-1, t.item(i-1, width))
		} else if t.from > 0 {
			add(2*t.from-1, wrapAll(margined([]line{t.earlier()}), width, t.noColor))
		}
	}
	var out [][]canvas.Cell
	at := place{block: -1}
	for k, rows := range slices.Backward(blocks) {
		if len(rows) > 0 && of[k] != at.block {
			at = place{block: of[k]}
		}
		for _, r := range rows {
			out = append(out, r)
			t.shown = append(t.shown, at)
			at.row++
		}
	}
	if len(out) > height {
		out = out[len(out)-height:]
		out[0] = wrap(text("…", dim), width, t.noColor)[0]
		t.shown = t.shown[len(t.shown)-height:]
		t.shown[0] = place{block: -1} // it is not a row of the conversation
	}
	return out
}

// left is the whole conversation, to be left in a terminal that scrolls: a
// command there is one row however long.
func (t *talk) left(width int) []row {
	var out []row
	if t.from > 0 {
		out = kept([]line{t.earlier()}, width, t.noColor)
	}
	t.offer = 0 // no key is taken any more
	e := 0
	for e < len(t.ends) && t.ends[e].at < t.from {
		e++
	}
	for i := t.from; i <= len(t.chat.Items); i++ {
		for ; e < len(t.ends) && (t.ends[e].at <= i || i == len(t.chat.Items)); e++ {
			out = append(out, kept(t.endsAt(e), width, t.noColor)...)
		}
		if i < len(t.chat.Items) {
			s := scene{words: t.words, chat: t.chat, from: t.from, live: t.over(), closing: true}
			out = append(out, kept(itemLines(s, i), width, t.noColor)...)
		}
	}
	return out
}

// margins are the cells left empty at each side of a screen, and the rows over
// and under it.
func margins(width, height int) (side, top int) {
	switch {
	case height < marginFromHeight:
		return 0, 0
	case width >= panelFrom:
		return wideMargin, 1
	case width >= marginFrom:
		return narrowMargin, 1
	}
	return 0, 1
}

// sides are the cells of each column of a screen.
type sides struct {
	left  int // before the column
	main  int // of the conversation and the box
	panel int // 0 if there is none
}

// alone is the column of a screen, of which panel cells are
// left for what is beside. What is over the width to read is left as margin.
func alone(width, height, panel int) sides {
	side, _ := margins(width, height)
	usable := width - 2*side
	main := min(usable-panel, readingWidth)
	return sides{left: side + (usable-panel-main)/2, main: main, panel: panel}
}

func columns(width, height int) sides {
	if width < panelFrom || height < compactBelow {
		return alone(width, height, 0)
	}
	return alone(width, height, min(width/3, mostPanel))
}
